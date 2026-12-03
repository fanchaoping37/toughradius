package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSysConfig_TableName(t *testing.T) {
	model := SysConfig{}
	assert.Equal(t, "sys_config", model.TableName())
}

func TestSysOpr_TableName(t *testing.T) {
	model := SysOpr{}
	assert.Equal(t, "sys_opr", model.TableName())
}

func TestSysOprLog_TableName(t *testing.T) {
	model := SysOprLog{}
	assert.Equal(t, "sys_opr_log", model.TableName())
}

func TestNetNode_TableName(t *testing.T) {
	model := NetNode{}
	assert.Equal(t, "net_node", model.TableName())
}

func TestNetNas_TableName(t *testing.T) {
	model := NetNas{}
	assert.Equal(t, "net_nas", model.TableName())
}

func TestRadiusProfile_TableName(t *testing.T) {
	model := RadiusProfile{}
	assert.Equal(t, "radius_profile", model.TableName())
}

func TestRadiusUser_TableName(t *testing.T) {
	model := RadiusUser{}
	assert.Equal(t, "radius_user", model.TableName())
}

func TestRadiusOnline_TableName(t *testing.T) {
	model := RadiusOnline{}
	assert.Equal(t, "radius_online", model.TableName())
}

func TestRadiusAccounting_TableName(t *testing.T) {
	model := RadiusAccounting{}
	assert.Equal(t, "radius_accounting", model.TableName())
}

func TestRadiusSessionActionAudit_TableName(t *testing.T) {
	model := RadiusSessionActionAudit{}
	assert.Equal(t, "radius_session_action_audit", model.TableName())
}

func TestRadiusAuthGrant_TableName(t *testing.T) {
	model := RadiusAuthGrant{}
	assert.Equal(t, "radius_auth_grant", model.TableName())
}

// TestAllModelsHaveTableName ensures every model listed in Tables implements TableName
func TestAllModelsHaveTableName(t *testing.T) {
	type tableNamer interface {
		TableName() string
	}

	for _, table := range Tables {
		t.Run("", func(t *testing.T) {
			_, ok := table.(tableNamer)
			assert.True(t, ok, "Model %T should implement TableName()", table)
		})
	}
}

// TestTableNameUniqueness ensures all table names are unique
func TestTableNameUniqueness(t *testing.T) {
	type tableNamer interface {
		TableName() string
	}

	tableNames := make(map[string]bool)

	for _, table := range Tables {
		if tn, ok := table.(tableNamer); ok {
			name := tn.TableName()
			assert.False(t, tableNames[name], "Table name %s is duplicated", name)
			tableNames[name] = true
		}
	}

	// Ensure all table names follow snake_case
	expectedNames := map[string]bool{
		"sys_config":                      true,
		"sys_opr":                         true,
		"sys_opr_log":                     true,
		"sys_cert":                        true,
		"net_node":                        true,
		"net_nas":                         true,
		"radius_profile":                  true,
		"radius_user":                     true,
		"radius_online":                   true,
		"radius_auth_grant":               true,
		"radius_session_action_audit":     true,
		"radius_coa_task":                 true,
		"radius_accounting":               true,
		"radius_upstream":                 true,
		"radius_realm_route":              true,
		"portal_nas":                      true,
		"portal_mac_binding":              true,
		"radius_acct_record":              true,
		"radius_acct_dedup":               true,
		"radius_auth_dedup":               true,
		"credential_secret":               true,
		"credential_secret_audit":         true,
		"radius_session_reconcile_marker": true,
		"billing_account":                 true,
		"billing_asset_flow":              true,
		"billing_plan":                    true,
		"billing_subscription":            true,
		"billing_session_usage":           true,
		"billing_charge":                  true,
		"billing_order":                   true,
		"billing_payment":                 true,
		"billing_card_batch":              true,
		"billing_card":                    true,
		"billing_ledger_entry":            true,
		"billing_refund":                  true,
		"billing_statement":               true,
		"billing_invoice":                 true,
		"billing_credit_event":            true,
		"sys_tenant":                      true,
		"sys_config_release":              true,
		"sys_license":                     true,
		"sys_webhook_subscription":        true,
		"sys_webhook_delivery":            true,
		"sys_schema_migration":            true,
		"sys_openapi_credential":          true,
	}

	assert.Equal(t, len(expectedNames), len(tableNames), "Table name count should match")

	for name := range tableNames {
		assert.True(t, expectedNames[name], "Unexpected table name: %s", name)
	}
}
