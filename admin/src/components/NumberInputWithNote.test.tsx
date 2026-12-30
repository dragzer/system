import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { NumberInputWithNote } from './NumberInputWithNote';

describe('NumberInputWithNote', () => {
  afterEach(cleanup);

  it('renders the unit suffix and formatted note right of the input', () => {
    const { container } = render(
      <NumberInputWithNote format={(v) => `${v}s`} label="有效期" suffix="秒" value={900} />,
    );

    expect(screen.getByLabelText('有效期').getAttribute('value')).toBe('900');
    expect(container.querySelector('.ant-input-number-suffix')?.textContent).toBe('秒');
    const note = container.querySelector('.number-input-note');
    expect(note?.textContent).toBe('900s');
    expect(note?.previousElementSibling?.contains(screen.getByLabelText('有效期'))).toBe(true);
  });

  it('emits numeric values and hides the note when cleared', () => {
    const onChange = vi.fn();
    const { container, rerender } = render(
      <NumberInputWithNote format={(v) => `${v}s`} label="有效期" onChange={onChange} value={900} />,
    );
    fireEvent.change(screen.getByLabelText('有效期'), { target: { value: '1200' } });
    expect(onChange).toHaveBeenCalledWith(1200);

    rerender(<NumberInputWithNote format={(v) => `${v}s`} label="有效期" onChange={onChange} value={null} />);
    expect(container.querySelector('.number-input-note')).toBeNull();
  });
});
