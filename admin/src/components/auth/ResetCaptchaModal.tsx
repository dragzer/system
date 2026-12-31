import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react';
import { Alert, Button, Modal, Slider, Spin } from 'antd';
import { RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { issueCaptchaApi, type CaptchaIssueResult } from '@/api/auth';

/** Pointer angle around the stage center, in degrees (-180, 180]. */
function pointerAngle(clientX: number, clientY: number, centerX: number, centerY: number): number {
  return (Math.atan2(clientY - centerY, clientX - centerX) * 180) / Math.PI;
}

/** Wrap an angle delta into (-180, 180] so crossing ±180° never jumps. */
function normalizeAngleDelta(delta: number): number {
  let next = delta;
  while (next > 180) next -= 360;
  while (next <= -180) next += 360;
  return next;
}

/** Fold any accumulated rotation into the [0, 360) range the backend expects. */
function normalizeAngle360(angle: number): number {
  return ((Math.round(angle) % 360) + 360) % 360;
}

/** Degrees per rotation keyboard press. */
const ROTATE_KEYBOARD_STEP = 5;
const ROTATE_KEYBOARD_BIG_STEP = 30;
/** Minimum accumulated rotation (degrees) before a drag counts as an answer. */
const ROTATE_MIN_ANSWER_DEG = 1;

interface ResetCaptchaModalProps {
  open: boolean;
  /** True while the send-code request is in flight (locks the dialog controls). */
  submitting?: boolean;
  error?: string;
  onCancel: () => void;
  onSubmit: (captchaId: string, captchaCode: string) => void;
}

/**
 * Self-contained slider/click/rotate puzzle dialog for password recovery.
 * Mirrors the answer JSON format of LoginFormPanel's inline captcha while using
 * image-space pixel coordinates directly (image rendered 1:1 at captcha.width).
 * Slide uses its track slider, click picks characters and rotate is direct
 * manipulation on the image (press and drag to spin, no slider).
 */
export function ResetCaptchaModal({ open, submitting = false, error, onCancel, onSubmit }: ResetCaptchaModalProps) {
  const { t } = useTranslation();
  const [captcha, setCaptcha] = useState<CaptchaIssueResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadFailed, setLoadFailed] = useState(false);
  const [sliderVal, setSliderVal] = useState(0);
  const [rotateAngle, setRotateAngle] = useState(0);
  const [draggingRotate, setDraggingRotate] = useState(false);
  const [points, setPoints] = useState<Array<{ x: number; y: number }>>([]);
  const rotateDrag = useRef<{
    accumulated: number;
    base: number;
    centerX: number;
    centerY: number;
    lastAngle: number;
  } | null>(null);

  const resetRotate = useCallback(() => {
    rotateDrag.current = null;
    setDraggingRotate(false);
    setRotateAngle(0);
  }, []);

  const refresh = useCallback(async () => {
    setLoading(true);
    setLoadFailed(false);
    setSliderVal(0);
    resetRotate();
    setPoints([]);
    try {
      const next = await issueCaptchaApi();
      setCaptcha(next);
    } catch {
      setCaptcha(null);
      setLoadFailed(true);
    } finally {
      setLoading(false);
    }
  }, [resetRotate]);

  useEffect(() => {
    if (!open) return;
    void refresh();
  }, [open, refresh]);

  const handleStageClick = (event: ReactMouseEvent<HTMLDivElement>) => {
    if (!captcha || captcha.captchaType !== 'click' || loading || submitting) return;
    const challengeLen = captcha.challengeLen ?? 0;
    if (points.length >= challengeLen) return;
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const x = Math.round(((event.clientX - rect.left) / rect.width) * captcha.width);
    const y = Math.round(((event.clientY - rect.top) / rect.height) * captcha.height);
    setPoints((current) => [...current, { x, y }]);
  };

  const beginRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!captcha || captcha.captchaType !== 'rotate' || loading || submitting) return;
    const rect = event.currentTarget.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    const centerX = rect.left + rect.width / 2;
    const centerY = rect.top + rect.height / 2;
    rotateDrag.current = {
      accumulated: 0,
      base: rotateAngle,
      centerX,
      centerY,
      lastAngle: pointerAngle(event.clientX, event.clientY, centerX, centerY),
    };
    setDraggingRotate(true);
  };

  const moveRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = rotateDrag.current;
    if (!drag) return;
    const angle = pointerAngle(event.clientX, event.clientY, drag.centerX, drag.centerY);
    const delta = normalizeAngleDelta(angle - drag.lastAngle);
    drag.lastAngle = angle;
    drag.accumulated += delta;
    setRotateAngle(drag.base + drag.accumulated);
  };

  const endRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    const drag = rotateDrag.current;
    if (!drag) {
      resetRotate();
      return;
    }
    // The up position may travel a bit past the last move; fold it in before settling.
    const angle = pointerAngle(event.clientX, event.clientY, drag.centerX, drag.centerY);
    const finalAngle = drag.base + drag.accumulated + normalizeAngleDelta(angle - drag.lastAngle);
    setDraggingRotate(false);
    rotateDrag.current = null;
    setRotateAngle(finalAngle);
  };

  const cancelRotate = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    resetRotate();
  };

  const handleRotateKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (!captcha || captcha.captchaType !== 'rotate' || loading || submitting) return;
    const step = event.shiftKey ? ROTATE_KEYBOARD_BIG_STEP : ROTATE_KEYBOARD_STEP;
    if (event.key === 'ArrowRight' || event.key === 'ArrowUp') setRotateAngle((current) => current + step);
    else if (event.key === 'ArrowLeft' || event.key === 'ArrowDown') setRotateAngle((current) => current - step);
    else return;
    event.preventDefault();
  };

  const sliderMax = Math.max(1, (captcha?.width ?? 300) - (captcha?.pieceSize ?? 56));

  const handleConfirm = () => {
    if (!captcha || loading || submitting) return;
    if (captcha.captchaType === 'click') {
      const challengeLen = captcha.challengeLen ?? 0;
      if (challengeLen <= 0 || points.length !== challengeLen) return;
      onSubmit(captcha.captchaId, JSON.stringify({ points: points.map((p) => [p.x, p.y]) }));
      return;
    }
    if (captcha.captchaType === 'rotate') {
      if (Math.abs(rotateAngle) < ROTATE_MIN_ANSWER_DEG) return;
      onSubmit(captcha.captchaId, JSON.stringify({ angle: normalizeAngle360(rotateAngle) }));
      return;
    }
    if (sliderVal <= 0) return;
    onSubmit(captcha.captchaId, JSON.stringify({ x: Math.round(sliderVal), y: captcha.pieceTop }));
  };

  const rotateReady = Math.abs(rotateAngle) >= ROTATE_MIN_ANSWER_DEG;
  const confirmDisabled = loading || submitting || !captcha || (
    captcha.captchaType === 'click'
      ? points.length !== (captcha.challengeLen ?? 0)
      : captcha.captchaType === 'rotate'
        ? !rotateReady
        : sliderVal <= 0
  );

  return (
    <Modal
      centered
      className="reset-captcha-modal"
      footer={[
        <Button key="cancel" disabled={submitting} onClick={onCancel}>
          {t('common.cancel')}
        </Button>,
        <Button key="ok" type="primary" disabled={confirmDisabled} loading={submitting} onClick={handleConfirm}>
          {t('auth.captchaConfirm')}
        </Button>,
      ]}
      open={open}
      title={t('auth.captchaTitle')}
      onCancel={() => { if (!submitting) onCancel(); }}
    >
      <div className="reset-captcha-body">
        {error ? <Alert showIcon type="error" message={error} style={{ marginBottom: 12 }} /> : null}
        <div className="reset-captcha-toolbar">
          <span>
            {captcha?.captchaType === 'click'
              ? t('auth.captchaClickHint')
              : captcha?.captchaType === 'rotate'
                ? t('auth.captchaRotateResetHint')
                : t('auth.passwordReset.captchaHintSlide')}
          </span>
          <Button
            aria-label={t('auth.captchaRefreshLabel')}
            disabled={loading || submitting}
            icon={<RefreshCw size={14} />}
            size="small"
            type="text"
            onClick={() => void refresh()}
          />
        </div>
        {loading ? (
          <div className="reset-captcha-stage reset-captcha-stage--state">
            <Spin />
          </div>
        ) : loadFailed || !captcha ? (
          <div className="reset-captcha-stage reset-captcha-stage--state">
            <Button size="small" onClick={() => void refresh()}>{t('auth.captchaRefreshLabel')}</Button>
          </div>
        ) : captcha.captchaType === 'click' ? (
          <div className="reset-captcha-stage" style={{ width: captcha.width }} onClick={handleStageClick}>
            <div style={{ position: 'relative', lineHeight: 0, cursor: 'pointer' }}>
              <img src={captcha.imageBase64} alt={t('auth.captchaTitle')} width={captcha.width} height={captcha.height} draggable={false} />
              {points.map((point, index) => (
                <span
                  key={`${point.x}-${point.y}-${index}`}
                  className="reset-captcha-dot"
                  style={{ left: `${(point.x / captcha.width) * 100}%`, top: `${(point.y / captcha.height) * 100}%` }}
                >
                  {index + 1}
                </span>
              ))}
            </div>
            {points.length > 0 ? (
              <Button size="small" type="link" disabled={submitting} onClick={() => setPoints([])}>
                {t('auth.captchaReset')}
              </Button>
            ) : null}
          </div>
        ) : captcha.captchaType === 'rotate' ? (
          <div
            aria-label={t('auth.captchaRotateResetHint')}
            aria-valuemax={360}
            aria-valuemin={0}
            aria-valuenow={normalizeAngle360(rotateAngle)}
            className={`reset-captcha-stage reset-captcha-rotate-stage${draggingRotate ? ' is-dragging' : ''}`}
            role="slider"
            style={{ width: captcha.width }}
            tabIndex={0}
            onKeyDown={handleRotateKeyDown}
            onPointerCancel={cancelRotate}
            onPointerDown={beginRotate}
            onPointerMove={moveRotate}
            onPointerUp={endRotate}
          >
            <img
              src={captcha.imageBase64}
              alt={t('auth.captchaTitle')}
              width={captcha.width}
              height={captcha.height}
              style={{ transform: `rotate(${rotateAngle}deg)` }}
              draggable={false}
            />
          </div>
        ) : (
          <div className="reset-captcha-stage" style={{ width: captcha.width }}>
            <div style={{ position: 'relative', lineHeight: 0 }}>
              <img src={captcha.imageBase64} alt={t('auth.captchaTitle')} width={captcha.width} height={captcha.height} draggable={false} />
              <img
                src={captcha.pieceBase64}
                alt=""
                draggable={false}
                style={{
                  position: 'absolute',
                  left: sliderVal,
                  top: captcha.pieceTop,
                  width: captcha.pieceSize,
                  height: captcha.pieceSize,
                  pointerEvents: 'none',
                }}
              />
            </div>
          </div>
        )}
        {captcha && captcha.captchaType === 'slide' ? (
          <Slider
            min={0}
            max={sliderMax}
            value={sliderVal}
            disabled={loading || submitting}
            tooltip={{ open: false }}
            onChange={(value) => setSliderVal(typeof value === 'number' ? value : 0)}
          />
        ) : null}
      </div>
    </Modal>
  );
}
