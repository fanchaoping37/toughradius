package app

import (
	"context"
	"os"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"
	"github.com/talkincode/toughradius/v9/internal/billing"
	"github.com/talkincode/toughradius/v9/internal/domain"
	"github.com/talkincode/toughradius/v9/pkg/metrics"
	"go.uber.org/zap"
)

var cronParser = cron.NewParser(
	cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
)

func (a *Application) initJob() {
	loc, _ := time.LoadLocation(a.appConfig.System.Location)
	a.sched = cron.New(cron.WithLocation(loc), cron.WithParser(cronParser))

	var err error
	_, err = a.sched.AddFunc("@every 30s", func() {
		go a.SchedSystemMonitorTask()
		go a.SchedProcessMonitorTask()
	})
	if err != nil {
		zap.S().Errorf("init job error %s", err.Error())
	}

	_, err = a.sched.AddFunc("@daily", func() {
		a.gormDB.
			Where("opt_time < ? ", time.Now().
				Add(-time.Hour*24*365)).Delete(domain.SysOprLog{})
	})

	if err != nil {
		zap.S().Errorf("init job error %s", err.Error())
	}

	_, err = a.sched.AddFunc("@daily", func() {
		a.SchedClearExpireData()
	})

	if err != nil {
		zap.S().Errorf("init job error %s", err.Error())
	}

	_, err = a.sched.AddFunc("@every 5m", func() {
		go a.SchedAccountingReconciliation()
	})
	if err != nil {
		zap.S().Errorf("init job error %s", err.Error())
	}

	// Credit control is opt-in: it only runs when an explicit suspend or warn
	// threshold is configured, so a fresh installation never suspends accounts
	// by default.
	_, err = a.sched.AddFunc("@every 1h", func() {
		go a.SchedCreditControl()
	})
	if err != nil {
		zap.S().Errorf("init job error %s", err.Error())
	}

	a.sched.Start()
}

// SchedAccountingReconciliation closes Stop-Missing sessions and replays
// accounting packets that were never consumed by the normal handler. Both
// operations are idempotent, so overlapping/crashed runs cannot double-charge.
func (a *Application) SchedAccountingReconciliation() {
	defer func() {
		if err := recover(); err != nil {
			zap.S().Error("accounting reconciliation panic", err)
		}
	}()
	if a.gormDB == nil {
		return
	}
	engine := billing.NewEngine(a.gormDB)
	interim := a.ConfigMgr().GetInt("radius", "AcctInterimInterval")
	if interim <= 0 {
		interim = 300
	}
	// Require several missed interim intervals before declaring a session
	// stale, matching SchedClearExpireData's online-session grace period.
	cutoff := time.Now().UTC().Add(-time.Duration(interim*6) * time.Second)
	result, err := engine.ReconcileSessions(context.Background(), cutoff, 500)
	if err != nil {
		zap.L().Warn("scheduled session reconciliation failed",
			zap.String("namespace", "billing"), zap.Error(err))
	} else if result.MarkedStopMissing > 0 || len(result.Errors) > 0 {
		zap.L().Info("scheduled session reconciliation",
			zap.String("namespace", "billing"),
			zap.Int("scanned", result.Scanned),
			zap.Int("marked_stop_missing", result.MarkedStopMissing),
			zap.Strings("errors", result.Errors))
	}

	dead, err := engine.RestoreDeadLetters(context.Background(), 500)
	if err != nil {
		zap.L().Warn("scheduled dead-letter replay failed",
			zap.String("namespace", "billing"), zap.Error(err))
	} else if dead.Replayed > 0 || len(dead.Errors) > 0 {
		zap.L().Info("scheduled dead-letter replay",
			zap.String("namespace", "billing"),
			zap.Int("replayed", dead.Replayed),
			zap.Strings("errors", dead.Errors))
	}
}

// SchedCreditControl applies configured balance thresholds and, when enabled,
// disconnects live sessions of suspended accounts. It is a no-op unless a
// suspend or warn threshold is configured (in fen), so enabling the scheduler
// never suspends accounts by default.
func (a *Application) SchedCreditControl() {
	defer func() {
		if err := recover(); err != nil {
			zap.S().Error("credit control panic", err)
		}
	}()
	if a.gormDB == nil || a.ConfigMgr() == nil {
		return
	}
	cfg := a.ConfigMgr()
	warn := cfg.GetInt("billing", "CreditWarnFen")
	suspend := cfg.GetInt("billing", "CreditSuspendFen")
	restore := cfg.GetInt("billing", "CreditRestoreFen")
	if warn == 0 && suspend == 0 {
		return
	}
	thresholds := billing.CreditThresholds{
		WarnFen: int64(warn), SuspendFen: int64(suspend), RestoreFen: int64(restore),
		Operator: "scheduler", Reason: "credit-control",
	}
	engine := billing.NewEngine(a.gormDB)
	engine.SetSessionTerminator(a.sessionTerminator)
	result, err := engine.ApplyCreditControl(context.Background(), thresholds, time.Now().UTC())
	if err != nil {
		zap.L().Warn("scheduled credit control failed",
			zap.String("namespace", "billing"), zap.Error(err))
		return
	}
	if result.Suspended > 0 || result.Warned > 0 || result.Restored > 0 || len(result.Errors) > 0 {
		zap.L().Info("scheduled credit control",
			zap.String("namespace", "billing"),
			zap.Int("scanned", result.Scanned),
			zap.Int("warned", result.Warned),
			zap.Int("suspended", result.Suspended),
			zap.Int("restored", result.Restored),
			zap.Int("terminated", result.Terminated),
			zap.Strings("errors", result.Errors))
	}
}

// SchedSystemMonitorTask system monitor
func (a *Application) SchedSystemMonitorTask() {
	defer func() {
		if err := recover(); err != nil {
			zap.S().Error(err)
		}
	}()

	// Collect CPU usage
	_cpuuse, err := cpu.Percent(0, false)
	if err == nil && len(_cpuuse) > 0 {
		metrics.SetGauge("system_cpuuse", int64(_cpuuse[0]*100)) // Store as percentage * 100
	}

	// Collect memory usage
	_meminfo, err := mem.VirtualMemory()
	if err == nil {
		metrics.SetGauge("system_memuse", int64(_meminfo.Used/1024/1024)) //nolint:gosec // G115: memory MB value fits in int64
	}
}

// SchedProcessMonitorTask app process monitor
func (a *Application) SchedProcessMonitorTask() {
	defer func() {
		if err := recover(); err != nil {
			zap.S().Error(err)
		}
	}()

	p, err := process.NewProcess(int32(os.Getpid())) //nolint:gosec // G115: PID is always within int32 range
	if err != nil {
		return
	}

	// Collect process CPU usage
	cpuuse, err := p.CPUPercent()
	if err == nil {
		metrics.SetGauge("toughradius_cpuuse", int64(cpuuse*100)) // Store as percentage * 100
	}

	// Collect process memory usage
	meminfo, err := p.MemoryInfo()
	if err == nil {
		metrics.SetGauge("toughradius_memuse", int64(meminfo.RSS/1024/1024)) //nolint:gosec // G115: memory MB value fits in int64
	}
}

// SchedClearExpireData purges stale operational data and is registered as a
// @daily cron job by initJob.
//
// It performs two independent cleanups:
//   - radius_online: deletes rows that have not refreshed for at least three
//     radius.AcctInterimInterval periods, reclaiming sessions left dangling by a
//     missed Accounting-Stop. A live session updates every interim interval, so
//     requiring several missed updates avoids dropping active sessions (which
//     would also under-count the per-user concurrency limit).
//   - radius_accounting: deletes terminated records whose AcctStopTime predates
//     the radius.AccountingHistoryDays retention window. The window defaults to
//     90 days (config seed); a value of 0 disables accounting cleanup entirely.
//     Active sessions carry a zero AcctStopTime (stamped only at Accounting-Stop)
//     and are always excluded, so an online session never loses its billing row.
//
// Any panic is recovered and logged so a cleanup failure never crashes the
// scheduler goroutine.
func (a *Application) SchedClearExpireData() {
	defer func() {
		if err := recover(); err != nil {
			zap.S().Error(err)
		}
	}()

	// Reclaim dangling online sessions. A healthy session refreshes every
	// AcctInterimInterval, so only delete rows that have missed several updates
	// to avoid dropping live sessions.
	interim := a.ConfigMgr().GetInt("radius", "AcctInterimInterval")
	if interim <= 0 {
		interim = 300
	}
	onlineStaleWindow := time.Duration(interim*3) * time.Second
	a.gormDB.Where("last_update <= ?",
		time.Now().Add(-onlineStaleWindow)).
		Delete(&domain.RadiusOnline{})

	// Clean up accounting history. radius.AccountingHistoryDays is the retention
	// window in days; 0 disables accounting cleanup (matching the config schema's
	// "0=disabled" semantics), so a missing or zero value never silently purges
	// data. The acct_stop_time > epoch guard excludes active sessions, whose
	// AcctStopTime is the zero value (0001-01-01) until Accounting-Stop and would
	// otherwise sort before every cutoff and be deleted immediately.
	idays := a.ConfigMgr().GetInt("radius", "AccountingHistoryDays")
	if idays > 0 {
		cutoff := time.Now().Add(-time.Hour * 24 * time.Duration(idays))
		a.gormDB.
			Where("acct_stop_time > ? AND acct_stop_time < ?", time.Unix(0, 0), cutoff).
			Delete(domain.RadiusAccounting{})
	}
}
