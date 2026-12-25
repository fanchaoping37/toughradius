// Administration resources for the second-development modules:
// RADIUS proxy upstreams, realm routes, Portal NAS, billing plans/accounts and
// CoA tasks. Kept in one file with a shared factory to stay maintainable.
import {
  List,
  Datagrid,
  TextField,
  ReferenceField,
  ReferenceInput,
  NumberField,
  BooleanField,
  DateField,
  Edit,
  SimpleForm,
  TextInput,
  NumberInput,
  SelectInput,
  Create,
  Show,
  SimpleShowLayout,
  TopToolbar,
  ListButton,
} from 'react-admin';
import {
  CloudQueue as ProxyIcon,
  Route as RouteIcon,
  Wifi as PortalIcon,
  AccountBalanceWallet as BillingIcon,
  Gavel as CoAIcon,
} from '@mui/icons-material';
import type { ReactElement } from 'react';
import { cloneElement } from 'react';
import { ActionButton } from '../components/ActionButton';
import { Replay as RetryIcon } from '@mui/icons-material';

type FieldKind = 'text' | 'number' | 'select' | 'date' | 'boolean' | 'reference';

interface FieldSpec {
  source: string;
  label?: string;
  kind?: FieldKind;
  choices?: Array<{ id: string | number; name: string }>;
  reference?: string;
}

interface ResourceSpec {
  name: string;
  label: string;
  fields: FieldSpec[];
  editable?: FieldSpec[];
  creatable?: FieldSpec[];
  actions?: ReactElement;
  showActions?: ReactElement;
}

// Shared renderers -----------------------------------------------------------

const renderField = (spec: FieldSpec, edit: boolean): ReactElement => {
  const kind = spec.kind ?? 'text';
  if (edit) {
    switch (kind) {
      case 'number':
        return <NumberInput source={spec.source} label={spec.label} />;
      case 'reference':
        return (
          <ReferenceInput source={spec.source} reference={spec.reference ?? ''}>
            <SelectInput optionText="name" label={spec.label} />
          </ReferenceInput>
        );
      case 'select':
        return (
          <SelectInput
            source={spec.source}
            label={spec.label}
            choices={spec.choices ?? []}
          />
        );
      case 'boolean':
        return (
          <SelectInput
            source={spec.source}
            label={spec.label}
            choices={[
              { id: 'enabled', name: '启用' },
              { id: 'disabled', name: '禁用' },
            ]}
          />
        );
      default:
        return <TextInput source={spec.source} label={spec.label} />;
    }
  }
  switch (kind) {
    case 'number':
      return <NumberField source={spec.source} label={spec.label} />;
    case 'reference':
      return (
        <ReferenceField source={spec.source} reference={spec.reference ?? ''} link="show">
          <TextField source="name" label={spec.label} />
        </ReferenceField>
      );
    case 'date':
      return <DateField source={spec.source} label={spec.label} showTime />;
    case 'boolean':
      return <BooleanField source={spec.source} label={spec.label} />;
    default:
      return <TextField source={spec.source} label={spec.label} />;
  }
};

const makeResource = (spec: ResourceSpec) => {
  const List_ = () => (
    <List actions={spec.actions}>
      <Datagrid rowClick="show">
        {spec.fields.map((f) => cloneElement(renderField(f, false), { key: f.source }))}
      </Datagrid>
    </List>
  );

  const Show_ = () => (
    <Show actions={spec.showActions ?? <TopToolbar><ListButton /></TopToolbar>}>
      <SimpleShowLayout>
        {spec.fields.map((f) => cloneElement(renderField(f, false), { key: f.source }))}
      </SimpleShowLayout>
    </Show>
  );

  const formFields = spec.editable ?? spec.creatable ?? [];
  const Edit_ = formFields.length
    ? () => (
        <Edit>
          <SimpleForm>
            {formFields.map((f) => cloneElement(renderField(f, true), { key: f.source }))}
          </SimpleForm>
        </Edit>
      )
    : undefined;

  const Create_ = spec.creatable?.length
    ? () => (
        <Create>
          <SimpleForm>
            {spec.creatable!.map((f) => cloneElement(renderField(f, true), { key: f.source }))}
          </SimpleForm>
        </Create>
      )
    : undefined;

  return { List: List_, Show: Show_, Edit: Edit_, Create: Create_ };
};

const statusChoices = [
  { id: 'enabled', name: '启用' },
  { id: 'disabled', name: '禁用' },
];

// 1. RADIUS upstreams -------------------------------------------------------
const disconnectModeChoices = [
  { id: 'coa', name: 'CoA/DM (3799)' },
  { id: 'radius', name: 'RADIUS Stop (1813)' },
];
const upstreamFields: FieldSpec[] = [
  { source: 'id', label: 'ID' },
  { source: 'name', label: '名称' },
  { source: 'addr', label: '地址' },
  { source: 'auth_port', label: '认证端口', kind: 'number' },
  { source: 'acct_port', label: '计费端口', kind: 'number' },
  { source: 'coa_port', label: 'CoA端口', kind: 'number' },
  { source: 'disconnect_mode', label: '下线模式', kind: 'select', choices: disconnectModeChoices },
  { source: 'role', label: '角色', kind: 'select', choices: [{ id: 'proxy', name: '代理' }, { id: 'replicate', name: '抄送' }] },
  { source: 'weight', label: '权重', kind: 'number' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
];
const upstreamForm: FieldSpec[] = [
  { source: 'name', label: '名称', kind: 'text' },
  { source: 'addr', label: '地址', kind: 'text' },
  { source: 'auth_port', label: '认证端口', kind: 'number' },
  { source: 'acct_port', label: '计费端口', kind: 'number' },
  { source: 'coa_port', label: 'CoA端口', kind: 'number' },
  { source: 'disconnect_mode', label: '下线模式', kind: 'select', choices: disconnectModeChoices },
  { source: 'secret', label: '共享密钥', kind: 'text' },
  { source: 'role', label: '角色', kind: 'select', choices: [{ id: 'proxy', name: '代理' }, { id: 'replicate', name: '抄送' }] },
  { source: 'weight', label: '权重', kind: 'number' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
  { source: 'remark', label: '备注', kind: 'text' },
];
const upstream = makeResource({
  name: 'radius-upstreams',
  label: 'RADIUS 上游',
  fields: upstreamFields,
  editable: upstreamForm,
  creatable: upstreamForm,
});
export const ProxyUpstreamList = upstream.List;
export const ProxyUpstreamEdit = upstream.Edit;
export const ProxyUpstreamCreate = upstream.Create;
export const ProxyUpstreamShow = upstream.Show;
export const ProxyUpstreamIcon = ProxyIcon;

// 2. Realm routes -----------------------------------------------------------
const routeFields: FieldSpec[] = [
  { source: 'id', label: 'ID' },
  { source: 'realm', label: '域' },
  { source: 'strategy', label: '策略', kind: 'select', choices: [{ id: 'single', name: '单发' }, { id: 'round_robin', name: '轮询' }, { id: 'weight', name: '加权' }] },
  { source: 'upstream_ids', label: '上游ID' },
  { source: 'user_prefix', label: '用户名前缀' },
  { source: 'user_suffix', label: '用户名后缀' },
  { source: 'mapped_password', label: '映射密码' },
  { source: 'acct_mode', label: '计费模式', kind: 'select', choices: [{ id: 'both', name: '双写' }, { id: 'forward', name: '转发' }, { id: 'local', name: '本地' }] },
  { source: 'dial_vendor', label: '代拨厂商' },
  { source: 'dial_filter_id', label: 'Filter-Id' },
  { source: 'dial_vendor_attrs_json', label: '厂商属性JSON' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
];
const routeForm: FieldSpec[] = [
  { source: 'realm', label: '域（* 为兜底）', kind: 'text' },
  { source: 'strategy', label: '策略', kind: 'select', choices: [{ id: 'single', name: '单发' }, { id: 'round_robin', name: '轮询' }, { id: 'weight', name: '加权' }] },
  { source: 'upstream_ids', label: '上游ID（逗号分隔）', kind: 'text' },
  { source: 'user_prefix', label: '用户名前缀', kind: 'text' },
  { source: 'user_suffix', label: '用户名后缀', kind: 'text' },
  { source: 'mapped_password', label: '映射密码', kind: 'text' },
  { source: 'acct_mode', label: '计费模式', kind: 'select', choices: [{ id: 'both', name: '双写' }, { id: 'forward', name: '转发' }, { id: 'local', name: '本地' }] },
  { source: 'dial_vendor', label: '代拨厂商（ruijie/drcom/panabit/ctcc/cmcc/cucc/xujing）', kind: 'text' },
  { source: 'dial_filter_id', label: 'Filter-Id（留空用厂商默认）', kind: 'text' },
  { source: 'dial_vendor_attrs_json', label: '厂商属性JSON（[{"type":26,"value_hex":"..."}]）', kind: 'text' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
];
const realmRoute = makeResource({
  name: 'radius-realm-routes',
  label: '域路由',
  fields: routeFields,
  editable: routeForm,
  creatable: routeForm,
});
export const RealmRouteList = realmRoute.List;
export const RealmRouteEdit = realmRoute.Edit;
export const RealmRouteCreate = realmRoute.Create;
export const RealmRouteShow = realmRoute.Show;
export const RealmRouteIcon = RouteIcon;

// 3. Portal NAS -------------------------------------------------------------
const portalNasFields: FieldSpec[] = [
  { source: 'id', label: 'ID' },
  { source: 'name', label: '名称' },
  { source: 'addr', label: '地址' },
  { source: 'port', label: '设备Portal端口', kind: 'number' },
  { source: 'secret', label: '密钥' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
  { source: 'remark', label: '备注' },
];
const portalNasForm: FieldSpec[] = [
  { source: 'name', label: '名称', kind: 'text' },
  { source: 'addr', label: '地址', kind: 'text' },
  { source: 'port', label: '设备Portal端口(默认2000)', kind: 'number' },
  { source: 'secret', label: '密钥', kind: 'text' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
  { source: 'remark', label: '备注', kind: 'text' },
];
const portalNas = makeResource({
  name: 'portal-nases',
  label: 'Portal设备',
  fields: portalNasFields,
  editable: portalNasForm,
  creatable: portalNasForm,
});
export const PortalNasList = portalNas.List;
export const PortalNasEdit = portalNas.Edit;
export const PortalNasCreate = portalNas.Create;
export const PortalNasShow = portalNas.Show;
export const PortalNasIcon = PortalIcon;

// 3a. Auth Portal path-index routing ----------------------------------------
const portalNasIndexFields: FieldSpec[] = [
  { source: 'id', label: 'ID' },
  { source: 'index', label: '认证入口索引' },
  { source: 'nas_id', label: '目标 Portal NAS', kind: 'reference', reference: 'portal-nases' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
  { source: 'remark', label: '备注' },
  { source: 'created_at', label: '创建时间', kind: 'date' },
];
const portalNasIndexForm: FieldSpec[] = [
  { source: 'index', label: '认证入口索引' },
  { source: 'nas_id', label: '目标 Portal NAS', kind: 'reference', reference: 'portal-nases' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
  { source: 'remark', label: '备注' },
];
const portalNasIndex = makeResource({
  name: 'portal-nas-indexes',
  label: 'Portal 入口映射',
  fields: portalNasIndexFields,
  editable: portalNasIndexForm,
  creatable: portalNasIndexForm,
  showActions: (
    <TopToolbar>
      <ListButton />
      <ActionButton
        label="删除入口映射"
        path="/portal-nas-indexes/:id"
        method="DELETE"
        useRecord
        color="error"
        confirmText="只删除此认证入口索引，不会删除 Portal NAS 设备。正在使用该入口的终端将无法继续通过此 URL 认证。"
      />
    </TopToolbar>
  ),
});
export const PortalNasIndexList = portalNasIndex.List;
export const PortalNasIndexEdit = portalNasIndex.Edit;
export const PortalNasIndexCreate = portalNasIndex.Create;
export const PortalNasIndexShow = portalNasIndex.Show;
export const PortalNasIndexIcon = PortalIcon;

// 3b. Portal MAC bindings (MAC_QUERY type 48 cache) ------------------------
const macBindingFields: FieldSpec[] = [
  { source: 'id', label: 'ID' },
  { source: 'mac', label: '终端MAC' },
  { source: 'username', label: '绑定账号' },
  { source: 'ssid', label: 'SSID' },
  { source: 'user_ip', label: '终端IP' },
  { source: 'nas_addr', label: '接入设备' },
  { source: 'expires_at', label: '有效期至', kind: 'date' },
  { source: 'status', label: '状态', kind: 'select', choices: statusChoices },
  { source: 'created_at', label: '创建时间', kind: 'date' },
];
const macBindingShowActions = (
  <TopToolbar>
    <ListButton />
    <ActionButton
      label="解绑用户 MAC"
      path="/portal-mac-bindings/:id"
      method="PUT"
      useRecord
      confirmText="将同时清除该账号 radius_user 中匹配的 mac_addr 和 bind_mac，并禁用 Portal 终端登记记录。解绑后 Type 48 与 RADIUS MAC 绑定策略均不再使用该 MAC。此操作不可自动恢复，请确认。"
      fields={[{
        name: 'status', label: '操作', type: 'select', required: true, defaultValue: 'disabled',
        options: [{ value: 'disabled', label: '解绑并禁用' }],
      }]}
    />
    <ActionButton
      label="删除记录"
      path="/portal-mac-bindings/:id"
      method="DELETE"
      useRecord
      color="error"
      confirmText="只删除 Portal 终端登记历史记录，不会清除 radius_user 的权威 MAC 绑定；如需真正解绑，请使用上方“解绑用户 MAC”。删除后该登记记录不可恢复。"
    />
  </TopToolbar>
);
const macBinding = makeResource({
  name: 'portal-mac-bindings',
  label: 'Portal MAC绑定',
  fields: macBindingFields,
  showActions: macBindingShowActions,
});
export const PortalMacBindingList = macBinding.List;
export const PortalMacBindingShow = macBinding.Show;
export const PortalMacBindingIcon = PortalIcon;

// 4. Billing plans / accounts (read-mostly) ---------------------------------
const accountFields: FieldSpec[] = [
  { source: 'id', label: 'ID' },
  { source: 'username', label: '用户名' },
  { source: 'balance_fen', label: '余额(分)', kind: 'number' },
  { source: 'time_seconds', label: '时长(秒)', kind: 'number' },
  { source: 'bytes_quota', label: '流量配额', kind: 'number' },
  { source: 'status', label: '状态' },
  { source: 'updated_at', label: '更新时间', kind: 'date' },
];
const billingAccount = makeResource({ name: 'billing/accounts', label: '计费账户', fields: accountFields });
export const BillingAccountList = billingAccount.List;
export const BillingAccountShow = billingAccount.Show;
export const BillingIconExport = BillingIcon;

const orderFields: FieldSpec[] = [
  { source: 'order_no', label: '订单号' },
  { source: 'account_id', label: '账户ID', kind: 'number' },
  { source: 'plan_id', label: '套餐ID', kind: 'number' },
  { source: 'amount_fen', label: '金额(分)', kind: 'number' },
  { source: 'channel', label: '渠道' },
  { source: 'status', label: '状态' },
  { source: 'created_at', label: '创建时间', kind: 'date' },
];
const billingOrder = makeResource({ name: 'billing/orders', label: '订单', fields: orderFields });
export const BillingOrderList = billingOrder.List;
export const BillingOrderShow = billingOrder.Show;

// 5. CoA tasks (read-only audit) --------------------------------------------
const coaTaskFields: FieldSpec[] = [
  { source: 'id', label: 'ID' },
  { source: 'session_id', label: '会话ID', kind: 'number' },
  { source: 'username', label: '用户名' },
  { source: 'action', label: '动作' },
  { source: 'status', label: '状态' },
  { source: 'identifier', label: 'Identifier', kind: 'number' },
  { source: 'error_cause', label: 'Error-Cause', kind: 'number' },
  { source: 'retry_count', label: '重试次数', kind: 'number' },
  { source: 'created_at', label: '创建时间', kind: 'date' },
];
const coaTask = makeResource({
  name: 'coa-tasks',
  label: 'CoA任务',
  fields: coaTaskFields,
  actions: (
    <TopToolbar>
      <ActionButton
        label="重试待发任务"
        path="/coa-tasks/retry"
        icon={<RetryIcon />}
        confirmText="重新投递所有 sending 状态的任务；未知/超时终局任务不会被自动重发。"
      />
    </TopToolbar>
  ),
});
export const CoATaskList = coaTask.List;
export const CoATaskShow = coaTask.Show;
export const CoATaskIcon = CoAIcon;

