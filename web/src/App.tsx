import { Admin, Resource, CustomRoutes } from 'react-admin';
import { Route } from 'react-router-dom';
import { Box, CircularProgress, Typography } from '@mui/material';
import { dataProvider } from './providers/dataProvider';
import { authProvider } from './providers/authProvider';
import { i18nProvider } from './i18n';
import Dashboard from './pages/Dashboard';
import AccountSettings from './pages/AccountSettings';
import { SystemConfigPage } from './pages/SystemConfigPage';
import { LoginPage } from './pages/LoginPage';
import { CustomLayout, CustomError } from './components';
import { theme, darkTheme } from './theme';

// 自定义加载组件，避免闪烁
const CustomLoading = () => (
  <Box
    sx={{
      display: 'flex',
      flexDirection: 'column',
      alignItems: 'center',
      justifyContent: 'center',
      minHeight: '100vh',
      backgroundColor: '#f8fafc',
      gap: 2,
    }}
  >
    <CircularProgress size={40} sx={{ color: '#2563eb' }} />
    <Typography variant="body1" color="text.secondary" sx={{ color: '#64748b' }}>
      正在加载...
    </Typography>
  </Box>
);

// 导入资源组件
import {
  RadiusUserList,
  RadiusUserEdit,
  RadiusUserCreate,
  RadiusUserShow,
} from './resources/radiusUsers';
import { OnlineSessionList, OnlineSessionShow } from './resources/onlineSessions';
import { AccountingList, AccountingShow } from './resources/accounting';
import {
  RadiusProfileList,
  RadiusProfileEdit,
  RadiusProfileCreate,
  RadiusProfileShow,
} from './resources/radiusProfiles';
import {
  NASList,
  NASEdit,
  NASCreate,
  NASShow,
} from './resources/nas';
import {
  NodeList,
  NodeEdit,
  NodeCreate,
  NodeShow,
} from './resources/nodes';
import {
  OperatorList,
  OperatorEdit,
  OperatorCreate,
  OperatorShow,
} from './resources/operators';
import {
  CertificateList,
  CertificateEdit,
  CertificateCreate,
  CertificateShow,
  CertificateIcon,
} from './resources/certificates';
import {
  ProxyUpstreamList, ProxyUpstreamEdit, ProxyUpstreamCreate, ProxyUpstreamShow, ProxyUpstreamIcon,
  RealmRouteList, RealmRouteEdit, RealmRouteCreate, RealmRouteShow, RealmRouteIcon,
  PortalNasList, PortalNasEdit, PortalNasCreate, PortalNasShow, PortalNasIcon,
  PortalNasIndexList, PortalNasIndexEdit, PortalNasIndexCreate, PortalNasIndexShow, PortalNasIndexIcon,
  PortalMacBindingList, PortalMacBindingShow, PortalMacBindingIcon,
  BillingAccountList, BillingAccountShow, BillingIconExport,
  BillingOrderList, BillingOrderShow,
  CoATaskList, CoATaskShow, CoATaskIcon,
} from './resources/proxy';
import {
  LedgerList, LedgerIconExport, RefundList, RefundIconExport,
  StatementList, StatementIconExport, InvoiceList, InvoiceIconExport,
  CreditEventList, CreditEventIconExport,
  SessionActionAuditList, SessionAuditIconExport,
} from './resources/finance';
import {
  ConfigReleaseList, ConfigReleaseIconExport,
  LicenseList, LicenseIconExport,
  WebhookSubscriptionList, WebhookIconExport,
  WebhookDeliveryList, TenantList, TenantIconExport,
} from './resources/operations';
import {
  SecretList, SecretIconExport,
  OperationLogList, OperationLogIconExport,
  MigrationStatusPage,
  BillingPlanList, PlanIconExport,
  SubscriptionList, SubscriptionIconExport,
  BillingChargeList, ChargeIconExport,
} from './resources/commercialOps';
import { OpenAPICredentialList, OpenAPIKeyIconExport } from './resources/openapiKeys';

const App = () => (
  <Admin
    dataProvider={dataProvider}
    authProvider={authProvider}
    i18nProvider={i18nProvider}
    dashboard={Dashboard}
    loginPage={LoginPage}
    title="TOUGHRADIUS v9"
    theme={theme}
    darkTheme={darkTheme}
    defaultTheme="light"
    layout={CustomLayout}
    loading={CustomLoading}
    error={CustomError}
    requireAuth
  >
    {/* RADIUS 用户管理 */}
    <Resource
      name="radius/users"
      list={RadiusUserList}
      edit={RadiusUserEdit}
      create={RadiusUserCreate}
      show={RadiusUserShow}
    />

    {/* 在线会话 */}
    <Resource
      name="radius/online"
      list={OnlineSessionList}
      show={OnlineSessionShow}
    />

    {/* 计费记录 */}
    <Resource
      name="radius/accounting"
      list={AccountingList}
      show={AccountingShow}
    />

    {/* RADIUS 配置 */}
    <Resource
      name="radius/profiles"
      list={RadiusProfileList}
      edit={RadiusProfileEdit}
      create={RadiusProfileCreate}
      show={RadiusProfileShow}
    />

    {/* NAS 设备管理 */}
    <Resource
      name="network/nas"
      list={NASList}
      edit={NASEdit}
      create={NASCreate}
      show={NASShow}
    />

    {/* 网络节点 */}
    <Resource
      name="network/nodes"
      list={NodeList}
      edit={NodeEdit}
      create={NodeCreate}
      show={NodeShow}
    />

    {/* 操作员管理 */}
    <Resource
      name="system/operators"
      list={OperatorList}
      edit={OperatorEdit}
      create={OperatorCreate}
      show={OperatorShow}
    />

    {/* 证书管理 */}
    <Resource
      name="system/certificate"
      list={CertificateList}
      edit={CertificateEdit}
      create={CertificateCreate}
      show={CertificateShow}
      icon={CertificateIcon}
    />

    {/* 二开：RADIUS 代理与漫游 */}
    <Resource name="radius-upstreams" list={ProxyUpstreamList} edit={ProxyUpstreamEdit}
      create={ProxyUpstreamCreate} show={ProxyUpstreamShow} icon={ProxyUpstreamIcon} />
    <Resource name="radius-realm-routes" list={RealmRouteList} edit={RealmRouteEdit}
      create={RealmRouteCreate} show={RealmRouteShow} icon={RealmRouteIcon} />
    <Resource name="portal-nases" list={PortalNasList} edit={PortalNasEdit}
      create={PortalNasCreate} show={PortalNasShow} icon={PortalNasIcon} />
    <Resource name="portal-nas-indexes" list={PortalNasIndexList} edit={PortalNasIndexEdit}
      create={PortalNasIndexCreate} show={PortalNasIndexShow} icon={PortalNasIndexIcon} />
    <Resource name="portal-mac-bindings" list={PortalMacBindingList}
      show={PortalMacBindingShow} icon={PortalMacBindingIcon} />
    <Resource name="billing/accounts" list={BillingAccountList} show={BillingAccountShow} icon={BillingIconExport} />
    <Resource name="billing/orders" list={BillingOrderList} show={BillingOrderShow} />
    <Resource name="coa-tasks" list={CoATaskList} show={CoATaskShow} icon={CoATaskIcon} />
    <Resource name="billing/ledger" list={LedgerList} icon={LedgerIconExport} />
    <Resource name="billing/refunds" list={RefundList} icon={RefundIconExport} />
    <Resource name="billing/statements" list={StatementList} icon={StatementIconExport} />
    <Resource name="billing/invoices" list={InvoiceList} icon={InvoiceIconExport} />
    <Resource name="billing/credit-events" list={CreditEventList} icon={CreditEventIconExport} />
    <Resource name="session-action-audits" list={SessionActionAuditList} icon={SessionAuditIconExport} />
    <Resource name="system/config/releases" list={ConfigReleaseList} icon={ConfigReleaseIconExport} />
    <Resource name="system/licenses" list={LicenseList} icon={LicenseIconExport} />
    <Resource name="system/webhooks" list={WebhookSubscriptionList} icon={WebhookIconExport} />
    <Resource name="system/webhook-deliveries" list={WebhookDeliveryList} />
    <Resource name="system/tenants" list={TenantList} icon={TenantIconExport} />
    <Resource name="system/secrets" list={SecretList} icon={SecretIconExport} />
    <Resource name="system/operation-logs" list={OperationLogList} icon={OperationLogIconExport} />
    <Resource name="billing/plans" list={BillingPlanList} icon={PlanIconExport} />
    <Resource name="billing/subscriptions" list={SubscriptionList} icon={SubscriptionIconExport} />
    <Resource name="billing/charges" list={BillingChargeList} icon={ChargeIconExport} />
    <Resource name="system/openapi/credentials" list={OpenAPICredentialList} icon={OpenAPIKeyIconExport} />

    {/* 自定义路由 */}
    <CustomRoutes>
      <Route path="/account/settings" element={<AccountSettings />} />
      <Route path="/system/config" element={<SystemConfigPage />} />
      <Route path="/system/migrations" element={<MigrationStatusPage />} />
    </CustomRoutes>
    </Admin>
);

export default App;
