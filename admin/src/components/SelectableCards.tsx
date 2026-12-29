import type { ReactNode } from 'react';
import { Check } from 'lucide-react';
import './selectable-cards.css';

export interface SelectableCardOption {
  disabled?: boolean;
  icon?: ReactNode;
  label: string;
  value: boolean | number | string;
}

interface Props {
  disabled?: boolean;
  options: SelectableCardOption[];
  value?: Array<boolean | number | string>;
  onChange?: (value: Array<boolean | number | string>) => void;
}

/** Compact card-style multi-select: icon, label and a check mark when selected. */
export function SelectableCards({
  disabled = false,
  options,
  value,
  onChange,
}: Props) {
  const selected = Array.isArray(value) ? value : [];
  const toggle = (optionValue: boolean | number | string) => {
    if (disabled) return;
    const next = selected.includes(optionValue)
      ? selected.filter((item) => item !== optionValue)
      : options
          .filter(
            (item) =>
              !item.disabled &&
              (item.value === optionValue || selected.includes(item.value)),
          )
          .map((item) => item.value);
    onChange?.(next);
  };

  return (
    <div className="selectable-cards">
      {options.map((option) => {
        const checked = selected.includes(option.value);
        const itemDisabled = disabled || !!option.disabled;
        return (
          <label
            key={String(option.value)}
            className={`selectable-card${checked ? ' is-selected' : ''}${itemDisabled ? ' is-disabled' : ''}`}
          >
            <input
              checked={checked}
              className="selectable-card-input"
              disabled={itemDisabled}
              type="checkbox"
              onChange={() => toggle(option.value)}
            />
            {option.icon ? (
              <span aria-hidden="true" className="selectable-card-icon">
                {option.icon}
              </span>
            ) : null}
            <span className="selectable-card-label">{option.label}</span>
            <span aria-hidden="true" className="selectable-card-check">
              {checked ? <Check size={14} strokeWidth={2.6} /> : null}
            </span>
          </label>
        );
      })}
    </div>
  );
}
