// Finance audit resources: double-entry ledger, refunds, statements, invoices,
// credit events and dynamic-authorization audit. Read columns are paired with
// the commercial write actions exposed by the admin API (generate/settle,
// invoice/void, credit-control, reconciliation/refund and audit export).
import {
  Datagrid,
  DateField,
  List,
  NumberField,
  TextField,
  BooleanField,
  TopToolbar,
  useNotify,
} from 'react-admin';
import {
  AccountBalance as LedgerIcon,
  MoneyOff as RefundIcon,
  Receipt as StatementIcon,
  Description as InvoiceIcon,
  WarningAmber as CreditEventIcon,
  History as SessionAuditIcon,
  PlayArrow as GenerateIcon,
  GetApp as ExportIcon,
  CheckCircle as SettleIcon,
  Add as InvoiceNewIcon,
  Block as VoidIcon,
  Bolt as CreditRunIcon,
  Settings as PolicyIcon,
  Sync as ReconcileIcon,
  RestartAlt as RebootIcon,
  Replay as DeadLetterIcon,
  Send as RefundIconAction,
} from '@mui/icons-material';
import { ActionButton } from '../components/ActionButton';
import { useApiMutation } from '../hooks/useApiMutation';
import { useState } from 'react';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField as MuiTextField } from '@mui/material';

const downloadBlob = (data: string, filename: string, mime: string) => {
  const blob = new Blob([data], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
};

export const LedgerList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <TextField source="entry_no" label="分录号" />
      <TextField source="biz_type" label="业务类型" />
      <TextField source="account_code" label="科目" />
      <TextField source="direction" label="方向" />
      <NumberField source="amount_fen" label="金额(分)" />
      <TextField source="ref_id" label="引用" />
      <NumberField source="account_id" label="账户ID" />
      <DateField source="created_at" label="时间" showTime />
    </Datagrid>
  </List>
);

// Reconciliation actions: stale-session close, NAS-reboot CDR repair and
// dead-letter replay. Cutoff/event time are supplied by the operator so the
// engine never fabricates a NAS event timestamp.
const ReconciliationActions = () => (
  <TopToolbar>
    <ActionButton
      label="会话对账"
      path="/billing/reconciliation"
      icon={<ReconcileIcon />}
      fields={[
        { name: 'cutoff', label: '截止时间(RFC3339，留空=30分钟前)', helperText: '例如 2026-12-02T10:00:00Z' },
        { name: 'batch_size', label: '批量大小', type: 'number', defaultValue: '200' },
      ]}
    />
    <ActionButton
      label="NAS重启对账"
      path="/billing/reconciliation/nas-reboot"
      icon={<RebootIcon />}
      fields={[
        { name: 'nas_addr', label: 'NAS地址', required: true },
        { name: 'event_time', label: '事件时间(RFC3339)', required: true, helperText: '例如 2026-12-02T10:00:00Z' },
        { name: 'batch_size', label: '批量大小', type: 'number', defaultValue: '200' },
      ]}
    />
    <ActionButton
      label="死信重放"
      path="/billing/reconciliation/dead-letters"
      icon={<DeadLetterIcon />}
      fields={[{ name: 'limit', label: '最大条数', type: 'number', defaultValue: '100' }]}
    />
  </TopToolbar>
);

// Refund requires an Idempotency-Key header; generate a fresh UUID per submit
// so repeated clicks cannot double-credit the customer.
const RefundAction = () => {
  const [open, setOpen] = useState(false);
  const [orderNo, setOrderNo] = useState('');
  const [amount, setAmount] = useState('');
  const [reason, setReason] = useState('');
  const notify = useNotify();
  const mutation = useApiMutation<unknown>({
    onSuccess: () => {
      setOpen(false);
      notify('退款成功', { type: 'success' });
    },
    onError: (error) => notify('退款失败：' + error.message, { type: 'error' }),
  });
  return (
    <>
      <Button size="small" variant="outlined" color="error" startIcon={<RefundIconAction />} onClick={() => setOpen(true)}>
        退款
      </Button>
      <Dialog open={open} onClose={() => setOpen(false)} fullWidth maxWidth="sm">
        <DialogTitle>订单退款</DialogTitle>
        <DialogContent>
          <MuiTextField fullWidth margin="dense" size="small" label="订单号" required value={orderNo} onChange={(e) => setOrderNo(e.target.value)} />
          <MuiTextField fullWidth margin="dense" size="small" label="退款金额(分)" type="number" required value={amount} onChange={(e) => setAmount(e.target.value)} />
          <MuiTextField fullWidth margin="dense" size="small" label="退款原因" value={reason} onChange={(e) => setReason(e.target.value)} />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpen(false)}>取消</Button>
          <Button
            variant="contained"
            color="error"
            disabled={mutation.isPending || !orderNo || !amount}
            onClick={() => mutation.mutate({
              path: '/billing/refunds',
              method: 'POST',
              body: { order_no: orderNo, amount_fen: amount, reason },
              headers: { 'Idempotency-Key': crypto.randomUUID() },
            })}
          >
            {mutation.isPending ? '处理中…' : '确认退款'}
          </Button>
        </DialogActions>
      </Dialog>
    </>
  );
};

export const RefundList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }} actions={<ReconciliationActions />}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <TextField source="refund_no" label="退款单号" />
      <TextField source="order_no" label="订单号" />
      <NumberField source="amount_fen" label="金额(分)" />
      <TextField source="status" label="状态" />
      <TextField source="reason" label="原因" />
      <TextField source="operator" label="操作员" />
      <DateField source="created_at" label="时间" showTime />
      <RefundAction />
    </Datagrid>
  </List>
);

// Monthly statements (账期结算)
const StatementActions = () => (
  <TopToolbar>
    <ActionButton
      label="生成账期账单"
      path="/billing/statements/generate"
      icon={<GenerateIcon />}
      confirmText="按账期生成账单；重复生成同一账期是幂等的。"
      fields={[
        { name: 'period', label: '账期(YYYY-MM)', required: true, helperText: '例如 2026-12' },
        { name: 'account_id', label: '账户ID(留空=全部账户)', type: 'number' },
      ]}
    />
    <ActionButton
      label="导出CSV"
      path="/billing/statements/export"
      method="GET"
      icon={<ExportIcon />}
      fields={[{ name: 'period', label: '账期(YYYY-MM)', required: true, defaultValue: new Date().toISOString().slice(0, 7) }]}
      onSuccess={(data) => {
        const period = new Date().toISOString().slice(0, 7);
        downloadBlob(String(data ?? ''), `statements-${period}.csv`, 'text/csv;charset=utf-8');
      }}
    />
  </TopToolbar>
);

const SettleStatementButton = () => (
  <ActionButton
    label="结算"
    path="/billing/statements/:id/settle"
    useRecord
    method="POST"
    size="small"
    variant="text"
    color="success"
    icon={<SettleIcon />}
    confirmText="结算后账单金额锁定，请确认已核对账本。"
  />
);

export const StatementList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }} actions={<StatementActions />}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <TextField source="period" label="账期" />
      <NumberField source="account_id" label="账户ID" />
      <TextField source="username" label="用户" />
      <NumberField source="opening_cash_fen" label="期初(分)" />
      <NumberField source="payments_fen" label="充值(分)" />
      <NumberField source="charges_fen" label="消费(分)" />
      <NumberField source="refunds_fen" label="退款(分)" />
      <NumberField source="closing_cash_fen" label="期末(分)" />
      <TextField source="status" label="状态" />
      <DateField source="generated_at" label="生成时间" showTime />
      <SettleStatementButton />
    </Datagrid>
  </List>
);

// Formal invoices
const InvoiceActions = () => (
  <TopToolbar>
    <ActionButton
      label="开具发票"
      path="/billing/invoices"
      icon={<InvoiceNewIcon />}
      fields={[
        { name: 'account_id', label: '账户ID', type: 'number', required: true },
        { name: 'statement_id', label: '账单ID(可选)', type: 'number' },
        { name: 'amount_fen', label: '金额(分，留空=按账单)', type: 'number' },
        { name: 'buyer_name', label: '购方名称' },
        { name: 'buyer_tax_no', label: '购方税号' },
      ]}
    />
  </TopToolbar>
);

const VoidInvoiceButton = () => (
  <ActionButton
    label="作废"
    path="/billing/invoices/:id/void"
    useRecord
    size="small"
    variant="text"
    color="error"
    icon={<VoidIcon />}
    confirmText="作废后不可恢复，仅未支付发票可作废。"
    fields={[{ name: 'reason', label: '作废原因' }]}
  />
);

export const InvoiceList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }} actions={<InvoiceActions />}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <TextField source="invoice_no" label="发票号" />
      <NumberField source="account_id" label="账户ID" />
      <TextField source="period" label="账期" />
      <NumberField source="amount_fen" label="金额(分)" />
      <TextField source="buyer_name" label="购方" />
      <TextField source="buyer_tax_no" label="税号" />
      <TextField source="status" label="状态" />
      <DateField source="issued_at" label="开具时间" showTime />
      <VoidInvoiceButton />
    </Datagrid>
  </List>
);

// Credit-control decisions (warn / suspend / restore)
const CreditActions = () => (
  <TopToolbar>
    <ActionButton
      label="执行信用控制"
      path="/billing/credit-control/run"
      icon={<CreditRunIcon />}
      confirmText="按阈值扫描所有启用自动停机的账户，欠费账户将下发 RFC 5176 Disconnect。"
      fields={[
        { name: 'warn_fen', label: '预警阈值(分)', type: 'number', required: true },
        { name: 'suspend_fen', label: '停机阈值(分)', type: 'number', required: true },
        { name: 'restore_fen', label: '复机阈值(分)', type: 'number', required: true },
        { name: 'reason', label: '原因' },
        { name: 'at', label: '执行时间(RFC3339，留空=现在)', helperText: '仅用于审计与对账回放' },
      ]}
    />
  </TopToolbar>
);

const CreditPolicyButton = () => (
  <ActionButton
    label="信用策略"
    path="/billing/accounts/:id/credit-policy"
    useRecord
    size="small"
    variant="text"
    icon={<PolicyIcon />}
    fields={[
      { name: 'credit_limit_fen', label: '信用额度(分)', type: 'number', defaultValue: '0' },
      { name: 'billing_cycle_day', label: '账期日(1-28)', type: 'number', defaultValue: '1' },
      {
        name: 'auto_suspend', label: '允许自动停机', type: 'select', defaultValue: 'false',
        options: [{ value: 'false', label: '否' }, { value: 'true', label: '是' }],
      },
    ]}
  />
);

export const CreditEventList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }} actions={<CreditActions />}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <NumberField source="account_id" label="账户ID" />
      <TextField source="username" label="用户" />
      <TextField source="action" label="动作" />
      <NumberField source="balance_fen" label="余额(分)" />
      <NumberField source="threshold_fen" label="阈值(分)" />
      <TextField source="reason" label="原因" />
      <DateField source="created_at" label="时间" showTime />
      <CreditPolicyButton />
    </Datagrid>
  </List>
);

// Durable dynamic-authorization audit trail (CoA / Disconnect decisions)
const AuditExportActions = () => (
  <TopToolbar>
    <ActionButton
      label="导出审计(JSON)"
      path="/session-action-audits/export"
      method="GET"
      icon={<ExportIcon />}
      fields={[
        { name: 'format', label: '格式', type: 'select', defaultValue: 'json', options: [{ value: 'json', label: 'JSON' }, { value: 'csv', label: 'CSV' }] },
        { name: 'username', label: '用户(可选)' },
        { name: 'from', label: '起始时间(RFC3339，可选)' },
        { name: 'to', label: '结束时间(RFC3339，可选)' },
      ]}
      onSuccess={(data) => downloadBlob(JSON.stringify(data, null, 2), 'session-action-audits.json', 'application/json')}
    />
  </TopToolbar>
);

export const SessionActionAuditList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'ASC' }} actions={<AuditExportActions />}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <TextField source="action" label="动作" />
      <TextField source="username" label="用户" />
      <TextField source="acct_session_id" label="会话ID" />
      <TextField source="nas_addr" label="NAS" />
      <TextField source="target" label="目标" />
      <TextField source="operator_name" label="操作来源" />
      <BooleanField source="success" label="成功" />
      <TextField source="response_code" label="响应" />
      <NumberField source="error_cause" label="原因码" />
      <DateField source="triggered_at" label="时间" showTime />
    </Datagrid>
  </List>
);

export const LedgerIconExport = LedgerIcon;
export const RefundIconExport = RefundIcon;
export const StatementIconExport = StatementIcon;
export const InvoiceIconExport = InvoiceIcon;
export const CreditEventIconExport = CreditEventIcon;
export const SessionAuditIconExport = SessionAuditIcon;
