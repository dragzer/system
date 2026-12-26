import { useCallback, useEffect, useState, type MouseEvent as ReactMouseEvent } from 'react';
import { Alert, Button, Modal, Slider, Spin } from 'antd';
import { RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { issueCaptchaApi, type CaptchaIssueResult } from '@/api/auth';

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
 */
export function ResetCaptchaModal({ open, submitting = false, error, onCancel, onSubmit }: ResetCaptchaModalProps) {
  const { t } = useTranslation();
  const [captcha, setCaptcha] = useState<CaptchaIssueResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadFailed, setLoadFailed] = useState(false);
  const [sliderVal, setSliderVal] = useState(0);
  const [points, setPoints] = useState<Array<{ x: number; y: number }>>([]);

  const refresh = useCallback(async () => {
    setLoading(true);
    setLoadFailed(false);
    setSliderVal(0);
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
  }, []);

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

  const sliderMax = captcha?.captchaType === 'rotate'
    ? 360
    : Math.max(1, (captcha?.width ?? 300) - (captcha?.pieceSize ?? 56));

  const handleConfirm = () => {
    if (!captcha || loading || submitting) return;
    if (captcha.captchaType === 'click') {
      const challengeLen = captcha.challengeLen ?? 0;
      if (challengeLen <= 0 || points.length !== challengeLen) return;
      onSubmit(captcha.captchaId, JSON.stringify({ points: points.map((p) => [p.x, p.y]) }));
      return;
    }
    if (sliderVal <= 0) return;
    if (captcha.captchaType === 'rotate') {
      onSubmit(captcha.captchaId, JSON.stringify({ angle: Math.round(sliderVal) }));
      return;
    }
    onSubmit(captcha.captchaId, JSON.stringify({ x: Math.round(sliderVal), y: captcha.pieceTop }));
  };

  const confirmDisabled = loading || submitting || !captcha || (
    captcha.captchaType === 'click'
      ? points.length !== (captcha.challengeLen ?? 0)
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
                ? t('auth.captchaRotateHint')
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
          <div className="reset-captcha-stage" style={{ width: captcha.width }}>
            <img
              src={captcha.imageBase64}
              alt={t('auth.captchaTitle')}
              width={captcha.width}
              style={{ transform: `rotate(${Math.round(sliderVal)}deg)` }}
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
        {captcha && captcha.captchaType !== 'click' ? (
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
