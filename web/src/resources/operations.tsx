// Commercial operations resources: config releases, license status, webhook
// subscriptions/deliveries, tenants and migration status. Every governed
// mutation (publish/rollback, install/revoke, CRUD/retry/probe) is exposed as
// an explicit confirmed action calling the corresponding admin endpoint.
import {
  Datagrid,
  DateField,
  List,
  NumberField,
  TextField,
  BooleanField,
  TopToolbar,
} from 'react-admin';
import {
  History as ConfigReleaseIcon,
  VpnKey as LicenseIcon,
  Webhook as WebhookIcon,
  Business as TenantIcon,
  Storage as MigrationIcon,
  Add as AddIcon,
  Publish as PublishIcon,
  Undo as RollbackIcon,
  Block as RevokeIcon,
  Send as ProbeIcon,
  Replay as RetryIcon,
  Edit as EditIcon,
} from '@mui/icons-material';
import { ActionButton, ActionField } from '../components/ActionButton';

const releaseFields: ActionField[] = [
  { name: 'remark', label: '变更说明', type: 'textarea', required: true },
  { name: 'operator', label: '操作人', defaultValue: 'admin' },
];

export const ConfigReleaseList = () => (
  <List perPage={50} sort={{ field: 'version', order: 'DESC' }}
    actions={
      <TopToolbar>
        <ActionButton label="创建快照" path="/system/config/releases" icon={<AddIcon />} fields={releaseFields}
          confirmText="将当前全部 sys_config 快照为一个草稿版本。" />
      </TopToolbar>
    }>
    <Datagrid rowClick={false} bulkActionButtons={false}>
      <NumberField source="version" label="版本" />
      <TextField source="status" label="状态" />
      <TextField source="remark" label="说明" />
      <TextField source="published_by" label="发布人" />
      <DateField source="published_at" label="发布时间" showTime />
      <NumberField source="rolled_back_to" label="回滚至" />
      <ActionButton label="发布" path="/system/config/releases/:version/publish" useRecord
        size="small" variant="text" color="success" icon={<PublishIcon />}
        confirmText="发布后配置立即对所有节点生效，请确认已核对变更内容。" />
      <ActionButton label="回滚" path="/system/config/releases/:version/rollback" useRecord
        size="small" variant="text" color="warning" icon={<RollbackIcon />}
        confirmText="回滚该版本后配置恢复到上一版本，请确认。" />
    </Datagrid>
  </List>
);

export const LicenseList = () => (
  <List perPage={20} sort={{ field: 'id', order: 'DESC' }}
    actions={
      <TopToolbar>
        <ActionButton label="安装 License" path="/system/license" icon={<AddIcon />}
          confirmText="粘贴签发工具输出的签名载荷（payload）与签名（signature）。"
          fields={[
            { name: 'license_key', label: 'License Key', required: true },
            { name: 'payload', label: '签名载荷(JSON)', type: 'textarea', required: true, helperText: 'cmd/genlicense 输出的 payload' },
            { name: 'signature', label: '签名(十六进制)', required: true },
          ]} />
      </TopToolbar>
    }>
    <Datagrid bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="license_key" label="License Key" />
      <TextField source="customer" label="客户" />
      <TextField source="status" label="状态" />
      <NumberField source="max_nodes" label="最大节点" />
      <DateField source="issued_at" label="签发时间" showTime />
      <DateField source="expires_at" label="到期时间" showTime />
      <ActionButton label="吊销" path="/system/licenses/:id/revoke" useRecord
        size="small" variant="text" color="error" icon={<RevokeIcon />}
        confirmText="吊销后该 License 立即失效，正在运行的实例将在下次校验时拒绝。" />
    </Datagrid>
  </List>
);

const webhookFields: ActionField[] = [
  { name: 'name', label: '名称', required: true },
  { name: 'url', label: '回调URL', required: true },
  { name: 'events', label: '事件(逗号分隔，*=全部)', defaultValue: '*' },
  { name: 'secret', label: 'HMAC密钥', required: true, helperText: '用于 X-ToughRadius-Signature 签名，仅创建时提交' },
  {
    name: 'enabled', label: '启用', type: 'select', defaultValue: 'true',
    options: [{ value: 'true', label: '是' }, { value: 'false', label: '否' }],
  },
];

export const WebhookSubscriptionList = () => (
  <List perPage={50}
    actions={
      <TopToolbar>
        <ActionButton label="新增订阅" path="/system/webhooks" icon={<AddIcon />} fields={webhookFields} />
        <ActionButton label="发送探针事件" path="/system/webhooks/probe" icon={<ProbeIcon />}
          confirmText="向所有启用的订阅发送一条 test.webhook 事件，用于验证接收端签名与连通性。"
          fields={[{ name: 'event', label: '事件名', defaultValue: 'test.webhook' }]} />
      </TopToolbar>
    }>
    <Datagrid bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="name" label="名称" />
      <TextField source="url" label="URL" />
      <TextField source="events" label="事件" />
      <BooleanField source="enabled" label="启用" />
      <DateField source="updated_at" label="更新时间" showTime />
      <ActionButton label="修改" path="/system/webhooks/:id" useRecord method="PUT"
        size="small" variant="text" icon={<EditIcon />} fields={webhookFields}
        confirmText="修改订阅将覆盖原配置；密钥留空时后端会保留原值。" />
      <ActionButton label="删除" path="/system/webhooks/:id" useRecord method="DELETE"
        size="small" variant="text" color="error" confirmText="删除订阅后不再投递新事件。" />
    </Datagrid>
  </List>
);

export const WebhookDeliveryList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}
    actions={
      <TopToolbar>
        <ActionButton label="重试失败投递" path="/system/webhook-deliveries/retry" icon={<RetryIcon />}
          confirmText="重置所有失败投递-next_retry_at，使其尽快重新投递。"
          fields={[{ name: 'limit', label: '最大重试条数', type: 'number', defaultValue: '50' }]} />
      </TopToolbar>
    }>
    <Datagrid bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="event_id" label="事件ID" />
      <TextField source="event" label="事件" />
      <TextField source="status" label="状态" />
      <NumberField source="attempts" label="尝试次数" />
      <TextField source="last_error" label="最后错误" />
      <DateField source="next_retry_at" label="下次重试" showTime />
    </Datagrid>
  </List>
);

const tenantFields: ActionField[] = [
  { name: 'code', label: '租户编码', required: true },
  { name: 'name', label: '租户名称', required: true },
  {
    name: 'status', label: '状态', type: 'select', defaultValue: 'active',
    options: [{ value: 'active', label: '启用' }, { value: 'disabled', label: '停用' }],
  },
  { name: 'remark', label: '备注' },
];

export const TenantList = () => (
  <List perPage={50}
    actions={
      <TopToolbar>
        <ActionButton label="新增租户" path="/system/tenants" icon={<AddIcon />} fields={tenantFields} />
      </TopToolbar>
    }>
    <Datagrid bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="code" label="编码" />
      <TextField source="name" label="名称" />
      <TextField source="status" label="状态" />
      <TextField source="remark" label="备注" />
      <ActionButton label="修改" path="/system/tenants/:id" useRecord method="PUT"
        size="small" variant="text" icon={<EditIcon />}
        fields={tenantFields.filter((f) => f.name !== 'code')}
        confirmText="默认租户(ID=1)不可修改编码与状态。" />
    </Datagrid>
  </List>
);

export const ConfigReleaseIconExport = ConfigReleaseIcon;
export const LicenseIconExport = LicenseIcon;
export const WebhookIconExport = WebhookIcon;
export const TenantIconExport = TenantIcon;
export const MigrationIconExport = MigrationIcon;
