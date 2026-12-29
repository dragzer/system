package oauth

// Vendor endpoint defaults. Both the admin form (via catalog) and the runtime
// adapters read these constants, so there is only one source of truth.
const (
	WeChatAuthorizeDefault = "https://open.weixin.qq.com/connect/qrconnect"
	WeChatTokenDefault     = "https://api.weixin.qq.com/sns/oauth2/access_token"
	WeChatUserinfoDefault  = "https://api.weixin.qq.com/sns/userinfo"
	WeChatScopeDefault     = "snsapi_login"

	DingTalkAuthorizeDefault = "https://login.dingtalk.com/oauth2/auth"
	DingTalkTokenDefault     = "https://api.dingtalk.com/v1.0/oauth2/userAccessToken"
	DingTalkUserinfoDefault  = "https://api.dingtalk.com/v1.0/contact/users/me"
	DingTalkScopeDefault     = "openid"

	FeiShuAuthorizeDefault = "https://open.feishu.cn/open-apis/authen/v1/authorize"
	FeiShuTokenDefault     = "https://open.feishu.cn/open-apis/authen/v2/oauth/token"
	FeiShuUserinfoDefault  = "https://open.feishu.cn/open-apis/authen/v1/user_info"

	// 企业微信自建应用扫码登录：authorize 需要 corpid(appid) + agentid。
	WeComAuthorizeDefault  = "https://login.work.weixin.qq.com/wwlogin/sso/login"
	WeComTokenDefault      = "https://qyapi.weixin.qq.com/cgi-bin/gettoken"
	WeComUserinfoDefault   = "https://qyapi.weixin.qq.com/cgi-bin/auth/getuserinfo"
	WeComUserDetailDefault = "https://qyapi.weixin.qq.com/cgi-bin/user/get"

	// Apple Sign in with Apple: response_mode=form_post, client_secret is an
	// ES256 JWT signed by the developer's .p8 key.
	AppleAuthorizeDefault = "https://appleid.apple.com/auth/authorize"
	AppleTokenDefault     = "https://appleid.apple.com/auth/token"
	AppleJWKSURL          = "https://appleid.apple.com/auth/keys"
	AppleIssuer           = "https://appleid.apple.com"
	AppleScopeDefault     = "name email"

	GitLabAuthorizeDefault = "https://gitlab.com/oauth/authorize"
	GitLabTokenDefault     = "https://gitlab.com/oauth/token"
	GitLabUserinfoDefault  = "https://gitlab.com/api/v4/user"
	GitLabScopeDefault     = "read_user"

	GitHubAuthorizeDefault = "https://github.com/login/oauth/authorize"
	GitHubTokenDefault     = "https://github.com/login/oauth/access_token"
	GitHubUserinfoDefault  = "https://api.github.com/user"
	GitHubScopeDefault     = "read:user user:email"

	GoogleAuthorizeDefault = "https://accounts.google.com/o/oauth2/v2/auth"
	GoogleTokenDefault     = "https://oauth2.googleapis.com/token"
	GoogleUserinfoDefault  = "https://openidconnect.googleapis.com/v1/userinfo"
	GoogleScopeDefault     = "openid email profile"
)

// DefaultEndpointsFor returns the vendor defaults baked into the binary.
func DefaultEndpointsFor(providerType string) (Endpoints, bool) {
	switch providerType {
	case "wechat":
		return Endpoints{WeChatAuthorizeDefault, WeChatTokenDefault, WeChatUserinfoDefault, WeChatScopeDefault}, true
	case "dingtalk":
		return Endpoints{DingTalkAuthorizeDefault, DingTalkTokenDefault, DingTalkUserinfoDefault, DingTalkScopeDefault}, true
	case "feishu":
		return Endpoints{FeiShuAuthorizeDefault, FeiShuTokenDefault, FeiShuUserinfoDefault, ""}, true
	case "wecom":
		return Endpoints{WeComAuthorizeDefault, WeComTokenDefault, WeComUserinfoDefault, ""}, true
	case "apple":
		return Endpoints{AppleAuthorizeDefault, AppleTokenDefault, "", AppleScopeDefault}, true
	case "gitlab":
		return Endpoints{GitLabAuthorizeDefault, GitLabTokenDefault, GitLabUserinfoDefault, GitLabScopeDefault}, true
	case "github":
		return Endpoints{GitHubAuthorizeDefault, GitHubTokenDefault, GitHubUserinfoDefault, GitHubScopeDefault}, true
	case "google":
		return Endpoints{GoogleAuthorizeDefault, GoogleTokenDefault, GoogleUserinfoDefault, GoogleScopeDefault}, true
	default:
		return Endpoints{}, false
	}
}
