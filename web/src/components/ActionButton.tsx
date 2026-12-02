import { ReactNode, useState } from 'react';
import {
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  MenuItem,
  TextField,
} from '@mui/material';
import { useNotify, useRefresh, useRecordContext } from 'react-admin';
import { useApiMutation } from '../hooks/useApiMutation';
import { ApiError } from '../utils/apiClient';

export type ActionField = {
  name: string;
  label: string;
  defaultValue?: string;
  required?: boolean;
  type?: 'text' | 'number' | 'select' | 'textarea';
  options?: { value: string; label: string }[];
  helperText?: string;
};

type ActionButtonProps = {
  label: string;
  path: string;
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  fields?: ActionField[];
  confirmText?: string;
  icon?: ReactNode;
  color?: 'inherit' | 'primary' | 'secondary' | 'success' | 'error' | 'warning' | 'info';
  variant?: 'text' | 'outlined' | 'contained';
  size?: 'small' | 'medium';
  disabled?: boolean;
  /** Replace :id / :version tokens with values from the current row. */
  useRecord?: boolean;
  /** Extra headers, e.g. Idempotency-Key for refunds. */
  headers?: Record<string, string>;
  onSuccess?: (data: unknown) => void;
};

const resolvePath = (path: string, record: Record<string, unknown> | undefined) => {
  if (!record) return path;
  return path.replace(/:([A-Za-z0-9_]+)/g, (_match, key: string) => {
    const value = record[key];
    return value === undefined || value === null ? '' : String(value);
  });
};

/**
 * Generic admin action button: opens a dialog, optionally collects typed
 * parameters, calls an admin API endpoint and refreshes the current view.
 * Field values tagged `,string` on the Go side are sent as strings, which is
 * exactly what TextField produces, so integer-fen IDs stay lossless.
 */
export const ActionButton = ({
  label,
  path,
  method = 'POST',
  fields = [],
  confirmText,
  icon,
  color = 'primary',
  variant = 'outlined',
  size = 'small',
  disabled,
  useRecord = false,
  headers,
  onSuccess,
}: ActionButtonProps) => {
  const [open, setOpen] = useState(false);
  const [values, setValues] = useState<Record<string, string>>(() =>
    Object.fromEntries(fields.map((f) => [f.name, f.defaultValue ?? ''])),
  );
  const record = useRecordContext();
  const notify = useNotify();
  const refresh = useRefresh();

  const mutation = useApiMutation<unknown>({
    onSuccess: (data) => {
      setOpen(false);
      notify(label + ' 成功', { type: 'success' });
      refresh();
      onSuccess?.(data);
    },
    onError: (error) => {
      const message = error instanceof ApiError
        ? (error.body as { message?: string } | null)?.message ?? error.message
        : String(error);
      notify(label + ' 失败：' + message, { type: 'error' });
    },
  });

  const handleOpen = () => {
    setValues(Object.fromEntries(fields.map((f) => [f.name, f.defaultValue ?? ''])));
    setOpen(true);
  };

  const handleConfirm = () => {
    const missing = fields.find(
      (f) => f.required && !String(values[f.name] ?? '').trim(),
    );
    if (missing) {
      notify('请填写：' + missing.label, { type: 'warning' });
      return;
    }
    const body: Record<string, string | boolean> = {};
    fields.forEach((f) => {
      const raw = values[f.name] ?? '';
      if (raw === '') return;
      // Go structs use plain bool fields; JSON booleans are required rather
      // than "true"/"false" strings. Detect boolean select options.
      const isBooleanSelect =
        f.type === 'select' &&
        (f.options ?? []).length > 0 &&
        f.options!.every((o) => o.value === 'true' || o.value === 'false');
      body[f.name] = isBooleanSelect ? raw === 'true' : raw;
    });
    const target = resolvePath(path, useRecord ? (record as Record<string, unknown>) : undefined);
    mutation.mutate({
      path: target,
      method,
      body: method === 'GET' || method === 'DELETE' ? undefined : body,
      headers,
    });
  };

  return (
    <>
      <Button
        size={size}
        variant={variant}
        color={color}
        startIcon={icon}
        disabled={disabled || mutation.isPending}
        onClick={handleOpen}
      >
        {label}
      </Button>
      <Dialog open={open} onClose={() => setOpen(false)} fullWidth maxWidth="sm">
        <DialogTitle>{label}</DialogTitle>
        <DialogContent>
          {confirmText && <div style={{ marginBottom: 12 }}>{confirmText}</div>}
          {fields.map((f) => (
            <TextField
              key={f.name}
              select={f.type === 'select'}
              multiline={f.type === 'textarea'}
              minRows={f.type === 'textarea' ? 3 : undefined}
              fullWidth
              margin="dense"
              size="small"
              required={f.required}
              label={f.label}
              helperText={f.helperText}
              type={f.type === 'number' ? 'number' : 'text'}
              value={values[f.name] ?? ''}
              onChange={(event) =>
                setValues((prev) => ({ ...prev, [f.name]: event.target.value }))
              }
            >
              {(f.options ?? []).map((opt) => (
                <MenuItem key={opt.value} value={opt.value}>
                  {opt.label}
                </MenuItem>
              ))}
            </TextField>
          ))}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setOpen(false)} disabled={mutation.isPending}>
            取消
          </Button>
          <Button
            onClick={handleConfirm}
            variant="contained"
            color={color}
            disabled={mutation.isPending}
          >
            {mutation.isPending ? '处理中…' : '确认执行'}
          </Button>
        </DialogActions>
      </Dialog>
    </>
  );
};
