import useSegmentedStyle from 'antd/es/segmented/style';
import './segmented-multiple.css';

export interface SegmentedMultipleOption {
  disabled?: boolean;
  label: string;
  value: boolean | number | string;
}

interface Props {
  disabled?: boolean;
  options: SegmentedMultipleOption[];
  value?: Array<boolean | number | string>;
  onChange?: (value: Array<boolean | number | string>) => void;
}

/**
 * Segmented-style multi-select. antd's `Segmented` is single-choice only, so
 * this mirrors its DOM classes (and therefore its ConfigProvider theme tokens)
 * while letting several segments stay checked at once — e.g. a dual-surface
 * OAuth vendor serving both 平台用户 and 平台会员.
 */
export function SegmentedMultiple({
  disabled = false,
  options,
  value,
  onChange,
}: Props) {
  // antd v6 injects Segmented styles under a generated hash class; applying
  // the same hook gives this multi-select variant the exact theme tokens
  // (track background, selected thumb, radius, dark mode) as `<Segmented>`.
  const [hashId, cssVarCls] = useSegmentedStyle('ant-segmented');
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
    <div
      className={`ant-segmented segmented-multiple ${hashId} ${cssVarCls}`}
      role="group"
    >
      <div className="ant-segmented-group">
        {options.map((option) => {
          const checked = selected.includes(option.value);
          const itemDisabled = disabled || !!option.disabled;
          return (
            <label
              key={String(option.value)}
              className={`ant-segmented-item${checked ? " ant-segmented-item-selected" : ""}${itemDisabled ? " ant-segmented-item-disabled" : ""}`}
            >
              <input
                checked={checked}
                className="ant-segmented-item-input"
                disabled={itemDisabled}
                type="checkbox"
                onChange={() => toggle(option.value)}
              />
              <div className="ant-segmented-item-label" title={option.label}>
                {option.label}
              </div>
            </label>
          );
        })}
      </div>
    </div>
  );
}
