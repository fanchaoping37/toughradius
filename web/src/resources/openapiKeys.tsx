// Managed northbound API credentials. AppSecrets are written once to the
// secret vault and never returned by the list API; rotation writes a new
// version and invalidates the previous one.
import { Datagrid, DateField, List, NumberField, TextField, TopToolbar } from 'react-admin';
import { VpnKey as OpenAPIKeyIcon, Add as AddIcon, Autorenew as RotateIcon } from '@mui/icons-material';
import { ActionButton } from '../components/ActionButton';

export const OpenAPICredentialList = () => (
  <List perPage={50} sort={{ field: 'id', order: 'DESC' }}
    actions={
      <TopToolbar>
        <ActionButton
          label="新建 AppKey"
          path="/system/openapi/credentials"
          icon={<AddIcon />}
          confirmText="AppSecret 写入托管密钥库后仅显示元数据；请妥善保存明文，列表不会再次返回。"
          fields={[
            { name: 'app_key', label: 'AppKey', required: true, helperText: '北向客户端标识，不可包含 /' },
            { name: 'secret', label: 'AppSecret', required: true, helperText: '一次性写入托管密钥库' },
            { name: 'remark', label: '备注' },
            { name: 'operator', label: '操作人', defaultValue: 'admin' },
          ]}
        />
      </TopToolbar>
    }>
    <Datagrid rowClick={false} bulkActionButtons={false}>
      <NumberField source="id" label="ID" />
      <TextField source="app_key" label="AppKey" />
      <TextField source="secret_ref" label="密钥引用" />
      <TextField source="status" label="状态" />
      <TextField source="remark" label="备注" />
      <DateField source="created_at" label="创建时间" showTime />
      <DateField source="updated_at" label="更新时间" showTime />
      <ActionButton
        label="轮换密钥"
        path="/system/openapi/credentials/:id/rotate"
        useRecord
        size="small"
        variant="text"
        color="warning"
        icon={<RotateIcon />}
        confirmText="轮换后旧 AppSecret 立即失效，使用该密钥的北向客户端需同步更新。"
        fields={[
          { name: 'secret', label: '新 AppSecret', required: true },
          { name: 'operator', label: '操作人', defaultValue: 'admin' },
        ]}
      />
      <ActionButton
        label="停用"
        path="/system/openapi/credentials/:id"
        useRecord
        method="PUT"
        size="small"
        variant="text"
        color="error"
        confirmText="停用后该 AppKey 的所有北向请求将被拒绝。"
        fields={[
          {
            name: 'status', label: '状态', type: 'select', defaultValue: 'disabled',
            options: [{ value: 'active', label: '启用' }, { value: 'disabled', label: '停用' }],
          },
        ]}
      />
    </Datagrid>
  </List>
);

export const OpenAPIKeyIconExport = OpenAPIKeyIcon;
