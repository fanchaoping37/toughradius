import DashboardOutlinedIcon from '@mui/icons-material/DashboardOutlined';
import PeopleAltOutlinedIcon from '@mui/icons-material/PeopleAltOutlined';
import SensorsOutlinedIcon from '@mui/icons-material/SensorsOutlined';
import ReceiptLongOutlinedIcon from '@mui/icons-material/ReceiptLongOutlined';
import SettingsSuggestOutlinedIcon from '@mui/icons-material/SettingsSuggestOutlined';
import SettingsOutlinedIcon from '@mui/icons-material/SettingsOutlined';
import RouterOutlinedIcon from '@mui/icons-material/RouterOutlined';
import AccountTreeOutlinedIcon from '@mui/icons-material/AccountTreeOutlined';
import AdminPanelSettingsOutlinedIcon from '@mui/icons-material/AdminPanelSettingsOutlined';
import VerifiedUserOutlinedIcon from '@mui/icons-material/VerifiedUserOutlined';
import GavelOutlinedIcon from '@mui/icons-material/GavelOutlined';
import CloudQueueOutlinedIcon from '@mui/icons-material/CloudQueueOutlined';
import RouteOutlinedIcon from '@mui/icons-material/RouteOutlined';
import WifiOutlinedIcon from '@mui/icons-material/WifiOutlined';
import WalletOutlinedIcon from '@mui/icons-material/WalletOutlined';
import ShoppingCartOutlinedIcon from '@mui/icons-material/ShoppingCartOutlined';
import AccountBalanceOutlinedIcon from '@mui/icons-material/AccountBalanceOutlined';
import DescriptionOutlinedIcon from '@mui/icons-material/DescriptionOutlined';
import CreditCardOutlinedIcon from '@mui/icons-material/CreditCardOutlined';
import HistoryOutlinedIcon from '@mui/icons-material/HistoryOutlined';
import WebhookOutlinedIcon from '@mui/icons-material/WebhookOutlined';
import BusinessOutlinedIcon from '@mui/icons-material/BusinessOutlined';
import VpnKeyOutlinedIcon from '@mui/icons-material/VpnKeyOutlined';
import StorageOutlinedIcon from '@mui/icons-material/StorageOutlined';
import ArticleOutlinedIcon from '@mui/icons-material/ArticleOutlined';
import Inventory2OutlinedIcon from '@mui/icons-material/Inventory2Outlined';
import { Box, Typography, useTheme } from '@mui/material';
import {
  MenuItemLink,
  MenuProps,
  useGetIdentity,
  useTranslate,
} from 'react-admin';
import type { ReactElement } from 'react';

type MenuEntry = {
  to: string;
  label: string;
  icon: ReactElement;
  permissions?: string[];
};

type MenuGroup = {
  label: string;
  items: MenuEntry[];
  permissions?: string[];
};

// Every resource registered in App.tsx must be reachable from the menu.
// Commercial/billing/operations areas require admin or super identities.
const menuGroups: MenuGroup[] = [
  {
    label: 'menu.dashboard',
    items: [{ to: '/', label: 'menu.dashboard', icon: <DashboardOutlinedIcon /> }],
  },
  {
    label: 'menu.group_radius',
    items: [
      { to: '/radius/users', label: 'menu.radius_users', icon: <PeopleAltOutlinedIcon /> },
      { to: '/radius/profiles', label: 'menu.radius_profiles', icon: <SettingsSuggestOutlinedIcon /> },
      { to: '/radius/online', label: 'menu.online_sessions', icon: <SensorsOutlinedIcon /> },
      { to: '/radius/accounting', label: 'menu.accounting', icon: <ReceiptLongOutlinedIcon /> },
    ],
  },
  {
    label: 'menu.group_network',
    items: [
      { to: '/network/nodes', label: 'menu.network_nodes', icon: <AccountTreeOutlinedIcon /> },
      { to: '/network/nas', label: 'menu.nas_devices', icon: <RouterOutlinedIcon /> },
      { to: '/radius-upstreams', label: 'menu.upstreams', icon: <CloudQueueOutlinedIcon />, permissions: ['super', 'admin'] },
      { to: '/radius-realm-routes', label: 'menu.realm_routes', icon: <RouteOutlinedIcon />, permissions: ['super', 'admin'] },
      { to: '/portal-nases', label: 'menu.portal_nases', icon: <WifiOutlinedIcon />, permissions: ['super', 'admin'] },
      { to: '/portal-mac-bindings', label: 'menu.portal_mac_bindings', icon: <WifiOutlinedIcon />, permissions: ['super', 'admin'] },
    ],
  },
  {
    label: 'menu.group_billing',
    permissions: ['super', 'admin'],
    items: [
      { to: '/billing/accounts', label: 'menu.billing_accounts', icon: <WalletOutlinedIcon /> },
      { to: '/billing/plans', label: 'menu.billing_plans', icon: <Inventory2OutlinedIcon /> },
      { to: '/billing/subscriptions', label: 'menu.billing_subscriptions', icon: <CreditCardOutlinedIcon /> },
      { to: '/billing/charges', label: 'menu.billing_charges', icon: <ReceiptLongOutlinedIcon /> },
      { to: '/billing/orders', label: 'menu.billing_orders', icon: <ShoppingCartOutlinedIcon /> },
      { to: '/billing/ledger', label: 'menu.billing_ledger', icon: <AccountBalanceOutlinedIcon /> },
      { to: '/billing/refunds', label: 'menu.billing_refunds', icon: <CreditCardOutlinedIcon /> },
      { to: '/billing/statements', label: 'menu.billing_statements', icon: <DescriptionOutlinedIcon /> },
      { to: '/billing/invoices', label: 'menu.billing_invoices', icon: <DescriptionOutlinedIcon /> },
      { to: '/billing/credit-events', label: 'menu.billing_credit', icon: <CreditCardOutlinedIcon /> },
    ],
  },
  {
    label: 'menu.group_ops',
    permissions: ['super', 'admin'],
    items: [
      { to: '/coa-tasks', label: 'menu.coa_tasks', icon: <GavelOutlinedIcon /> },
      { to: '/session-action-audits', label: 'menu.session_audits', icon: <HistoryOutlinedIcon /> },
      { to: '/system/webhooks', label: 'menu.webhooks', icon: <WebhookOutlinedIcon /> },
      { to: '/system/webhook-deliveries', label: 'menu.webhook_deliveries', icon: <HistoryOutlinedIcon /> },
      { to: '/system/migrations', label: 'menu.migrations', icon: <StorageOutlinedIcon /> },
      { to: '/system/operation-logs', label: 'menu.operation_logs', icon: <ArticleOutlinedIcon /> },
    ],
  },
  {
    label: 'menu.group_system',
    permissions: ['super', 'admin'],
    items: [
      { to: '/system/config', label: 'menu.system_config', icon: <SettingsOutlinedIcon /> },
      { to: '/system/config/releases', label: 'menu.config_releases', icon: <HistoryOutlinedIcon /> },
      { to: '/system/tenants', label: 'menu.tenants', icon: <BusinessOutlinedIcon /> },
      { to: '/system/licenses', label: 'menu.licenses', icon: <VpnKeyOutlinedIcon /> },
      { to: '/system/secrets', label: 'menu.secrets', icon: <VpnKeyOutlinedIcon /> },
      { to: '/system/openapi/credentials', label: 'menu.openapi_credentials', icon: <VpnKeyOutlinedIcon /> },
      { to: '/system/operators', label: 'menu.operators', icon: <AdminPanelSettingsOutlinedIcon /> },
      { to: '/system/certificate', label: 'menu.certificates', icon: <VerifiedUserOutlinedIcon /> },
    ],
  },
];

const allowed = (level: string | undefined, permissions?: string[]) => {
  if (!permissions) return true;
  if (!level) return false;
  return permissions.includes(level);
};

export const CustomMenu = ({ dense, onMenuClick, logout }: MenuProps) => {
  const currentYear = new Date().getFullYear();
  const theme = useTheme();
  const isDark = theme.palette.mode === 'dark';
  const identityResult = useGetIdentity();
  const identity = identityResult.data as { level?: string } | undefined;
  const translate = useTranslate();
  const level = identity?.level;

  return (
    <Box
      sx={{
        height: '100%',
        display: 'flex',
        flexDirection: 'column',
        backgroundColor: isDark ? '#1e293b' : '#1e40af',
        color: '#ffffff',
        pt: 0,
        transition: 'background-color 0.3s ease',
      }}
    >
      <Box sx={{ flexGrow: 1, overflowY: 'auto', pt: 1, marginTop: 2 }}>
        {menuGroups
          .filter((group) => allowed(level, group.permissions))
          .map((group) => {
            const items = group.items.filter((item) => allowed(level, item.permissions));
            if (!items.length) return null;
            return (
              <Box key={group.label} sx={{ mb: 1 }}>
                <Typography
                  sx={{
                    px: 2,
                    py: 0.75,
                    fontSize: 11,
                    fontWeight: 700,
                    letterSpacing: 0.6,
                    textTransform: 'uppercase',
                    color: 'rgba(255,255,255,0.65)',
                  }}
                >
                  {translate(group.label, { _: group.label })}
                </Typography>
                {items.map((item) => (
                  <MenuItemLink
                    key={item.to}
                    to={item.to}
                    primaryText={translate(item.label, { _: item.label })}
                    leftIcon={item.icon}
                    dense={dense}
                    onClick={onMenuClick}
                  />
                ))}
              </Box>
            );
          })}
      </Box>

      <Box
        sx={{
          borderTop: '1px solid rgba(255, 255, 255, 0.1)',
          textAlign: 'center',
          px: 2,
          py: 3,
          fontSize: 12,
          color: 'rgba(255, 255, 255, 0.6)',
        }}
      >
        <div style={{ fontWeight: 600, marginBottom: 4 }}>TOUGHRADIUS v9</div>
        <div>© {currentYear} ALL RIGHTS RESERVED</div>
        {logout && <Box sx={{ mt: 2 }}>{logout}</Box>}
      </Box>
    </Box>
  );
};
