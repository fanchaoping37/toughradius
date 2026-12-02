package webserver

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/talkincode/toughradius/v9/internal/app"
	"github.com/talkincode/toughradius/v9/pkg/metrics"
	"github.com/talkincode/toughradius/v9/pkg/web"
)

// Operational endpoints used by Kubernetes probes and monitoring scrapes.
// They are intentionally unauthenticated but expose no business data: /live
// is process liveness, /ready probes the database, and /metrics renders only
// counter/gauge values already held in memory.

func registerOpsEndpoints(s *AdminServer) {
	s.root.GET("/live", func(c echo.Context) error {
		return c.JSON(http.StatusOK, web.RestSucc("OK"))
	})
	s.root.GET("/health", func(c echo.Context) error {
		db := s.appCtx.DB()
		if db == nil {
			return c.JSON(http.StatusServiceUnavailable, web.RestError("database unavailable"))
		}
		sqlDB, err := db.DB()
		if err != nil {
			return c.JSON(http.StatusServiceUnavailable, web.RestError("database handle unavailable"))
		}
		if err := sqlDB.Ping(); err != nil {
			return c.JSON(http.StatusServiceUnavailable, web.RestError("database ping failed"))
		}
		return c.JSON(http.StatusOK, web.RestSucc("OK"))
	})
	s.root.GET("/metrics", func(c echo.Context) error {
		values := map[string]int64{}
		for k, v := range app.GetAllRadiusMetrics() {
			values[k] = v
		}
		for k, v := range metrics.GetStore().GetAllCounters() {
			if _, exists := values[k]; !exists {
				values[k] = v
			}
		}
		for k, v := range metrics.GetStore().GetAllGauges() {
			key := k + "_gauge"
			values[key] = v
		}
		names := make([]string, 0, len(values))
		for k := range values {
			names = append(names, k)
		}
		sort.Strings(names)
		var buf strings.Builder
		buf.WriteString("# TYPE toughradius_metric gauge\n")
		for _, name := range names {
			sanitized := sanitizeMetricName(name)
			buf.WriteString(fmt.Sprintf("toughradius_metric{name=%q} %d\n", sanitized, values[name]))
		}
		c.Response().Header().Set(echo.HeaderContentType, "text/plain; version=0.0.4; charset=utf-8")
		return c.String(http.StatusOK, buf.String())
	})
}

func sanitizeMetricName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}
