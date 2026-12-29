/**
 * Fallback display labels for social provider types. The backend catalog
 * supplies `labelKey` for every enabled provider; this map keeps historical
 * bindings, audit rows and login logs readable even after a login plugin is
 * disabled.
 */
export const PROVIDER_TYPE_LABEL_KEYS: Record<string, string> = {
  apple: "system.settings.authProvider.typeApple",
  dingtalk: "system.settings.authProvider.typeDingtalk",
  douyin: "system.settings.authProvider.typeDouyin",
  feishu: "system.settings.authProvider.typeFeishu",
  github: "system.settings.authProvider.typeGithub",
  gitlab: "system.settings.authProvider.typeGitlab",
  google: "system.settings.authProvider.typeGoogle",
  wechat: "system.settings.authProvider.typeWechat",
  wechat_mini: "system.settings.authProvider.typeWechatMini",
  wechat_mp: "system.settings.authProvider.typeWechatMp",
  wecom: "system.settings.authProvider.typeWecom",
};

/**
 * Historical provider filter list (admin surface). Kept intact so audit and
 * log filters never regress when a plugin is disabled; the enabled catalog
 * supersedes it whenever available.
 */
export const PROVIDER_TYPES = [
  "apple",
  "dingtalk",
  "feishu",
  "github",
  "gitlab",
  "google",
  "wechat",
  "wecom",
] as const;
