import React, { useState } from 'react';
import { AlertTriangle, X } from 'lucide-react';

interface ConfirmDialogProps {
  open: boolean;
  title: string;
  description: string;
  confirmLabel?: string;
  danger?: boolean;
  requireReason?: boolean;
  reasonPlaceholder?: string;
  requireTypedText?: string;
  busy?: boolean;
  onCancel: () => void;
  onConfirm: (reason: string) => void | Promise<void>;
}

export const ConfirmDialog: React.FC<ConfirmDialogProps> = ({
  open,
  title,
  description,
  confirmLabel = 'Confirm',
  danger = true,
  requireReason = false,
  reasonPlaceholder = 'Enter operational reason...',
  requireTypedText,
  busy = false,
  onCancel,
  onConfirm,
}) => {
  const [reason, setReason] = useState('');
  const [typed, setTyped] = useState('');

  if (!open) return null;

  const reasonOk = !requireReason || reason.trim().length > 0;
  const typedOk = !requireTypedText || typed.trim() === requireTypedText;
  const canSubmit = reasonOk && typedOk && !busy;

  return (
    <div className="modal-backdrop" role="dialog" aria-modal="true" aria-labelledby="confirm-title">
      <div className="modal">
        <div className="modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <AlertTriangle size={18} color={danger ? 'var(--error)' : 'var(--warning)'} />
            <h2 id="confirm-title" className="modal-title">{title}</h2>
          </div>
          <button type="button" className="btn btn-ghost btn-sm" onClick={onCancel} aria-label="Close">
            <X size={16} />
          </button>
        </div>

        <p style={{ color: 'var(--text-secondary)', fontSize: 13 }}>{description}</p>

        {requireReason && (
          <div className="field">
            <label className="field-label">Reason (required for audit log)</label>
            <input
              className="input"
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              placeholder={reasonPlaceholder}
            />
          </div>
        )}

        {requireTypedText && (
          <div className="field">
            <label className="field-label">
              Type <code className="mono">{requireTypedText}</code> to confirm
            </label>
            <input
              className="input"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              placeholder={requireTypedText}
            />
          </div>
        )}

        <div className="modal-footer">
          <button type="button" className="btn btn-secondary" onClick={onCancel} disabled={busy}>
            Cancel
          </button>
          <button
            type="button"
            className={danger ? 'btn btn-danger' : 'btn btn-primary'}
            disabled={!canSubmit}
            onClick={() => void onConfirm(reason.trim())}
          >
            {busy ? 'Executing...' : confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
};
