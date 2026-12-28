import { AUTH_LOGO } from '@/constants/auth';
import { localizeBrandName, usePreferencesStore } from '@/stores/preferences';

export function AuthSlogan() {
  const prefs = usePreferencesStore((state) => state.preferences);
  const name = localizeBrandName(prefs.app.name, prefs.app.locale);
  return (
    <div className="auth-logo-mark">
      <img alt={name} height={42} src={AUTH_LOGO} width={42} />
      <span>{name}</span>
    </div>
  );
}
