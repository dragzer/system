import { InputNumber } from 'antd';
import type { InputNumberProps } from 'antd';

interface NumberInputWithNoteProps {
  /** Formats the current value into a muted note rendered right of the control. */
  format?: (value: number) => string;
  label?: string;
  suffix?: string;
  value?: number | null;
  onChange?: (value: number | null) => void;
}

/** Config-style numeric input (unit suffix inside the box) with a muted formatted note beside it. */
export function NumberInputWithNote({
  format,
  label,
  suffix,
  value,
  onChange,
  ...rest
}: NumberInputWithNoteProps & Omit<InputNumberProps<number>, 'label' | 'suffix' | 'value' | 'onChange'>) {
  const numeric = typeof value === 'number' && Number.isFinite(value) ? value : undefined;
  return (
    <div className="number-input-with-note">
      <InputNumber
        aria-label={label}
        {...rest}
        precision={0}
        suffix={suffix}
        value={numeric ?? null}
        onChange={(next) => onChange?.(next == null ? null : Number(next))}
      />
      {format && numeric != null ? <span className="number-input-note">{format(numeric)}</span> : null}
    </div>
  );
}
