// Missing commercial pages: Secret lifecycle, operation logs, schema
// migration status and the billing catalogue (plans / subscriptions /
// charges). All endpoints already exist on the admin API.
import {
  Datagrid,
  DateField,
  List,
  NumberField,
  TextField,
  BooleanField,
  TopToolbar,
  useRecordContext,
} from 'react-admin';
import {
  VpnKey as SecretIcon,
  Article as OperationLogIcon,
  Storage as MigrationIcon,
  Inventory as PlanIcon,
  CardMembership as SubscriptionIcon,
  ReceiptLong as ChargeIcon,
  History as AuditIcon,
} from '@mui/icons-material';
import {
  Button, Dialog, DialogContent, DialogTitle, Table, TableBody, TableCell, TableHead, TableRow,
  Paper, Typography, Box,
} from '@mui/material';
import { useEffect, useState } from 'react';
import { ActionButton } from '../components/ActionButton';
import { apiRequest } from '../utils/apiClient';

// ---- Secret lifecycle (metadata only; plaintext never returned) ----------

type SecretAuditRow = {
  id: number;
  type: string;
  ref: string;
  action: string;
  version: number;
  fingerprint: string;
  operator: string;
  client_ip: string;
  created_at: string;
};

const SecretAuditButton = () => {
  const record = useRecordContext<{ type: string; ref: string }>();
  const [open, setOpen] = useState(false);
  const [rows, setRows] = useState<SecretAuditRow[]>([]);
  const [error, setError] = useState('');

  const load = async () => {
    if (!record) return;
    setError('');
    try {
      const data = await apiRequest<SecretAuditRow[]>(
        `/system/secrets/${encodeURIComponent(record.type)}/${encodeURIComponent(record.ref)}/audit`,
      );
      setRows(Array.isArray(data) ? data : []);
    } catch (e) {
      setError(String(e));
    }
  };

  return (
    <>
      <Button size="small" variant="text" startIcon={<AuditIcon />} onClick={() => { setOpen(true); void load(); }}>
        审计
      </Button>
      <Dialog open={open} onClose={() => setOpen(false)} fullWidth maxWidth="md">
        <DialogTitle>Secret 变更审计：{record?.type} / {record?.ref}</DialogTitle>
        <DialogContent>
          {error && <Typography color="error">{error}</Typography>}
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>时间</TableCell><TableCell>动作</TableCell><TableCell>版本</TableCell>
                <TableCell>指纹</TableCell><TableCell>操作人</TableCell><TableCell>来源IP</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.id}>
                  <TableCell>{row.created_at}</TableCell>
                  <TableCell>{row.action}</TableCell>
                  <TableCell>{row.version}</TableCell>
                  <TableCell>{row.fingerprint}</TableCell>
                  <TableCell>{row.operator}</TableCell>
                  <TableCell>{row.client_ip}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </DialogContent>
      </Dialog>
    </>
  );
};

export const SecretList = () => (
  <List perPage={50}
    actions={
      <TopToolbar>
        <ActionButton
          label="存储/轮换 Secret"
          path="/system/secrets"
          icon={<SecretIcon />}
          confirmText="写入后旧版本立即失效；明文不会出现在列表或审计中。"
          fields={[
            {
              name: 'type', label: '类型', type: 'select', required: true, defaultValue: 'NAS_RADIUS',
              options: [
                { value: 'NAS_RADIUS', label: 'NAS_RADIUS（NAS 共享密钥）' },
                { value: 'RADIUS_UPSTREAM', label: 'RADIUS_UPSTREAM（上游 / RadSec）' },
                { value: 'PORTAL_NAS', label: 'PORTAL_NAS（Portal 设备）' },
                { value: 'PORTAL_MAC_TRIGGER', label: 'PORTAL_MAC_TRIGGER' },
                { value: 'WEB_JWT', label: 'WEB_JWT（管理 JWT）' },
                { value: 'OPEN_API', label: 'OPEN_API（北向 AppSecret）' },
                { value: 'LDAP_BIND_PASSWORD', label: 'LDAP_BIND_PASSWORD（LDAP 服务账号）' },
              ],
            },
            { name: 'ref', label: '引用名', required: true, helperText: '例如 NAS ID 或上游名称，不可包含 /' },
            { name: 'value', label: '密钥明文', required: true, helperText: '仅在写入时提交一次' },
          ]}
        />
      </TopToolbar>
    }>
    <Datagrid rowClick={false} bulkActionButtons={false}>
      <TextField source="type" label="类型" />
      <TextField source="ref" label="引用" />
      <NumberField source="version" label="版本" />
      <NumberField source="key_version" label="主密钥版本" />
      <TextField source="algorithm" label="算法" />
      <TextField source="fingerprint" label="指纹" />
      <TextField source="status" label="状态" />
      <SecretAuditButton />
    </Datagrid>
  </List>
);

// ---- Operation audit log --------------------------------------------------

export const OperationLogList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
    <Datagrid rowClick={false} bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="opr_name" label="操作员" />
      <TextField source="opr_ip" label="来源IP" />
      <TextField source="opt_action" label="动作" />
      <TextField source="opt_desc" label="说明" />
      <DateField source="opt_time" label="时间" showTime />
    </Datagrid>
  </List>
);

// ---- Schema migration status (custom object response) --------------------

type MigrationRow = { id: number; version: number; name: string; checksum: string; applied_at: string };
type MigrationStatus = { applied: MigrationRow[]; current_version: number; migration_mode: string };

export const MigrationStatusPage = () => {
  const [status, setStatus] = useState<MigrationStatus | null>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    apiRequest<MigrationStatus>('/system/migrations')
      .then(setStatus)
      .catch((e) => setError(String(e)));
  }, []);

  return (
    <Box p={3}>
      <Typography variant="h5" gutterBottom>Schema 迁移状态</Typography>
      {error && <Typography color="error">{error}</Typography>}
      {status && (
        <>
          <Paper sx={{ p: 2, mb: 2, display: 'flex', gap: 4 }}>
            <Typography>当前版本：<strong>{status.current_version}</strong></Typography>
            <Typography>迁移模式：<strong>{status.migration_mode}</strong></Typography>
            <Typography>已应用：<strong>{status.applied?.length ?? 0}</strong></Typography>
          </Paper>
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>版本</TableCell><TableCell>名称</TableCell><TableCell>校验和</TableCell><TableCell>应用时间</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {(status.applied ?? []).map((row) => (
                <TableRow key={row.id}>
                  <TableCell>{row.version}</TableCell>
                  <TableCell>{row.name}</TableCell>
                  <TableCell>{row.checksum}</TableCell>
                  <TableCell>{row.applied_at}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </>
      )}
    </Box>
  );
};

// ---- Billing catalogue: plans / subscriptions / charges -------------------

const chargeTypeOptions = [
  { value: 'monthly', label: '包月' }, { value: 'daily', label: '包天' },
  { value: 'time', label: '按时长' }, { value: 'traffic', label: '按流量' },
  { value: 'tiered', label: '阶梯' }, { value: 'capped', label: '封顶' },
  { value: 'combo', label: '组合' },
];

const planFields = [
  { name: 'name', label: '套餐名称', required: true },
  { name: 'charge_type', label: '计费方式', type: 'select' as const, required: true, defaultValue: 'monthly', options: chargeTypeOptions },
  { name: 'price_fen', label: '价格(分)', type: 'number' as const, defaultValue: '0' },
  { name: 'quota_seconds', label: '时长配额(秒)', type: 'number' as const, defaultValue: '0' },
  { name: 'quota_bytes', label: '流量配额(字节)', type: 'number' as const, defaultValue: '0' },
  { name: 'valid_days', label: '有效期(天)', type: 'number' as const, defaultValue: '30' },
  { name: 'max_terminals', label: '终端数上限', type: 'number' as const, defaultValue: '0' },
  { name: 'up_bps', label: '上行限速(bps)', type: 'number' as const, defaultValue: '0' },
  { name: 'down_bps', label: '下行限速(bps)', type: 'number' as const, defaultValue: '0' },
  { name: 'remark', label: '备注' },
];

export const BillingPlanList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}
    actions={
      <TopToolbar>
        <ActionButton label="新建套餐" path="/billing/plans" icon={<PlanIcon />} fields={planFields} />
      </TopToolbar>
    }>
    <Datagrid rowClick={false} bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="name" label="套餐" />
      <TextField source="charge_type" label="计费方式" />
      <NumberField source="price_fen" label="价格(分)" />
      <NumberField source="quota_seconds" label="时长配额" />
      <NumberField source="quota_bytes" label="流量配额" />
      <NumberField source="valid_days" label="有效期" />
      <TextField source="status" label="状态" />
      <DateField source="created_at" label="创建时间" showTime />
    </Datagrid>
  </List>
);

export const SubscriptionList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}
    actions={
      <TopToolbar>
        <ActionButton
          label="订阅套餐"
          path="/billing/subscriptions"
          icon={<SubscriptionIcon />}
          confirmText="订阅费用按幂等键只入账一次，重复提交不会二次扣费。"
          fields={[
            { name: 'account_id', label: '账户ID', type: 'number', required: true },
            { name: 'plan_id', label: '套餐ID', type: 'number', required: true },
            { name: 'days', label: '订阅天数', type: 'number', defaultValue: '30' },
            { name: 'source', label: '来源', defaultValue: 'admin' },
          ]}
        />
      </TopToolbar>
    }>
    <Datagrid rowClick={false} bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <NumberField source="account_id" label="账户ID" />
      <NumberField source="plan_id" label="套餐ID" />
      <DateField source="start_at" label="开始时间" showTime />
      <DateField source="end_at" label="结束时间" showTime />
      <TextField source="status" label="状态" />
      <DateField source="created_at" label="创建时间" showTime />
    </Datagrid>
  </List>
);

export const BillingChargeList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
    <Datagrid rowClick={false} bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="bill_no" label="账单号" />
      <NumberField source="account_id" label="账户ID" />
      <NumberField source="plan_id" label="套餐ID" />
      <TextField source="session_id" label="会话ID" />
      <TextField source="period" label="账期" />
      <NumberField source="usage_amount" label="用量" />
      <NumberField source="discount_fen" label="优惠(分)" />
      <NumberField source="amount_fen" label="金额(分)" />
      <BooleanField source="capped" label="已封顶" />
      <TextField source="status" label="状态" />
      <DateField source="created_at" label="创建时间" showTime />
    </Datagrid>
  </List>
);

export const SecretIconExport = SecretIcon;
export const OperationLogIconExport = OperationLogIcon;
export const MigrationIconExport = MigrationIcon;
export const PlanIconExport = PlanIcon;
export const SubscriptionIconExport = SubscriptionIcon;
export const ChargeIconExport = ChargeIcon;
