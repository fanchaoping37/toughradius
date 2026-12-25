package domain

var Tables = []interface{}{
	// System
	&SysConfig{},
	&SysOpr{},
	&SysOprLog{},
	&SysCert{},
	// Network
	&NetNode{},
	&NetNas{},
	// Radius
	&RadiusAccounting{},
	&RadiusOnline{},
	&RadiusAuthGrant{},
	&RadiusSessionActionAudit{},
	&RadiusCoATask{},
	&RadiusProfile{},
	&RadiusUser{},
	// Proxy subsystem
	&RadiusUpstream{},
	&RadiusRealmRoute{},
	// Portal V2 protocol subsystem
	&PortalNas{},
	&PortalNasIndex{},
	&PortalMacBinding{},
	// Accounting record / RFC 5080 dedup caches / reconciliation markers
	&RadiusAcctRecord{},
	&RadiusAcctDedup{},
	&RadiusAuthDedup{},
	&CredentialSecret{},
	&CredentialSecretAudit{},
	&RadiusSessionReconcileMarker{},
	// Billing and account assets
	&BillingAccount{},
	&BillingAssetFlow{},
	&BillingPlan{},
	&BillingSubscription{},
	&BillingSessionUsage{},
	&BillingCharge{},
	&BillingOrder{},
	&BillingPayment{},
	&BillingCardBatch{},
	&BillingCard{},
	&BillingLedgerEntry{},
	&BillingRefund{},
	&BillingStatement{},
	&BillingInvoice{},
	&BillingCreditEvent{},
	// Operations / commercial support
	&Tenant{},
	&ConfigRelease{},
	&License{},
	&WebhookSubscription{},
	&WebhookDelivery{},
	&SchemaMigration{},
	&OpenAPICredential{},
}
