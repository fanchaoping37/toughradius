// Finance audit resources: double-entry ledger and refund records.
// These pages are read-only; mutations go through billing/refunds API with
// Idempotency-Key and are audited server-side.
import {
  Datagrid,
  DateField,
  List,
  NumberField,
  TextField,
  BooleanField,
} from 'react-admin';
import {
  AccountBalance as LedgerIcon,
  MoneyOff as RefundIcon,
  Receipt as StatementIcon,
  Description as InvoiceIcon,
  WarningAmber as CreditEventIcon,
  History as SessionAuditIcon,
} from '@mui/icons-material';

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

export const RefundList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <TextField source="refund_no" label="退款单号" />
      <TextField source="order_no" label="订单号" />
      <NumberField source="amount_fen" label="金额(分)" />
      <TextField source="status" label="状态" />
      <TextField source="reason" label="原因" />
      <TextField source="operator" label="操作员" />
      <DateField source="created_at" label="时间" showTime />
    </Datagrid>
  </List>
);

// Monthly statements (账期结算)
export const StatementList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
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
    </Datagrid>
  </List>
);

// Formal invoices
export const InvoiceList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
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
    </Datagrid>
  </List>
);

// Credit-control decisions (warn / suspend / restore)
export const CreditEventList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}>
    <Datagrid rowClick={false}>
      <NumberField source="id" label="ID" />
      <NumberField source="account_id" label="账户ID" />
      <TextField source="username" label="用户" />
      <TextField source="action" label="动作" />
      <NumberField source="balance_fen" label="余额(分)" />
      <NumberField source="threshold_fen" label="阈值(分)" />
      <TextField source="reason" label="原因" />
      <DateField source="created_at" label="时间" showTime />
    </Datagrid>
  </List>
);

// Durable dynamic-authorization audit trail (CoA / Disconnect decisions)
export const SessionActionAuditList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'ASC' }}>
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
