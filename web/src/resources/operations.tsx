// Commercial operations resources: config releases, license status, webhook
// subscriptions/deliveries, tenants and migration status. Mutations with side
// effects (publish, rollback, retry, revoke) are exposed through confirm
// buttons that call the corresponding admin actions; the base pages are
// read-only to keep the governed workflow explicit.
import {
  Datagrid,
  DateField,
  List,
  NumberField,
  TextField,
  BooleanField,
} from 'react-admin';
import {
  History as ConfigReleaseIcon,
  VpnKey as LicenseIcon,
  Webhook as WebhookIcon,
  Business as TenantIcon,
  Storage as MigrationIcon,
} from '@mui/icons-material';

export const ConfigReleaseList = () => (
  <List perPage={50} sort={{ field: 'version', order: 'DESC' }}>
    <Datagrid rowClick="show" bulkActionButtons={false}>
      <NumberField source="version" />
      <TextField source="status" />
      <TextField source="remark" />
      <TextField source="published_by" />
      <DateField source="published_at" showTime />
      <NumberField source="rolled_back_to" />
    </Datagrid>
  </List>
);

export const LicenseList = () => (
  <List perPage={20} sort={{ field: 'id', order: 'DESC' }}>
    <Datagrid bulkActionButtons={false}>
      <TextField source="license_key" />
      <TextField source="customer" />
      <TextField source="status" />
      <NumberField source="max_nodes" />
      <DateField source="issued_at" showTime />
      <DateField source="expires_at" showTime />
    </Datagrid>
  </List>
);

export const WebhookSubscriptionList = () => (
  <List perPage={50}>
    <Datagrid bulkActionButtons={false}>
      <TextField source="name" />
      <TextField source="url" />
      <TextField source="events" />
      <BooleanField source="enabled" />
      <DateField source="updated_at" showTime />
    </Datagrid>
  </List>
);

export const WebhookDeliveryList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
    <Datagrid bulkActionButtons={false}>
      <NumberField source="id" />
      <TextField source="event_id" />
      <TextField source="event" />
      <TextField source="status" />
      <NumberField source="attempts" />
      <TextField source="last_error" />
      <DateField source="next_retry_at" showTime />
    </Datagrid>
  </List>
);

export const TenantList = () => (
  <List perPage={50}>
    <Datagrid bulkActionButtons={false}>
      <TextField source="code" />
      <TextField source="name" />
      <TextField source="status" />
      <TextField source="remark" />
    </Datagrid>
  </List>
);

export const ConfigReleaseIconExport = ConfigReleaseIcon;
export const LicenseIconExport = LicenseIcon;
export const WebhookIconExport = WebhookIcon;
export const TenantIconExport = TenantIcon;
export const MigrationIconExport = MigrationIcon;
