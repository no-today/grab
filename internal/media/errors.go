// media 模块的统一错误契约。
// 全部站点以 Code 分类失败，CLI 据 Code 生成提示与退出码。
package media

import (
	"errors"
	"fmt"
)

// Code 是失败的机器可读分类。
type Code string

const (
	ErrUnsupported   Code = "unsupported"    // 没有提取器能识别该 URL
	ErrNotFound      Code = "not_found"      // 内容已删除、私密或 ID 无效
	ErrLoginRequired Code = "login_required" // 需要 Cookie 登录态
	ErrRateLimited   Code = "rate_limited"   // 站点限流或风控
	ErrGeoBlocked    Code = "geo_blocked"    // 地区限制
	ErrChanged       Code = "site_changed"   // 站点结构变化，提取器需要更新
	ErrNeedsRuntime  Code = "needs_runtime"  // 缺少 JS 运行时、FFmpeg 或浏览器层
	ErrNetwork       Code = "network"        // 网络或 HTTP 层失败
)

// Error 携带站点名与分类，包裹底层原因。
type Error struct {
	Code Code
	Site string
	Msg  string
	Err  error
}

func (e *Error) Error() string {
	s := e.Msg
	if e.Site != "" {
		s = e.Site + ": " + s
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// Errorf 构造一个无底层原因的分类错误。
func Errorf(code Code, site, format string, args ...any) error {
	return &Error{Code: code, Site: site, Msg: fmt.Sprintf(format, args...)}
}

// Wrap 以分类包裹底层原因。err 为 nil 时返回 nil。
func Wrap(code Code, site string, err error, msg string) error {
	if err == nil {
		return nil
	}
	return &Error{Code: code, Site: site, Msg: msg, Err: err}
}

// CodeOf 返回错误链上第一个 Error 的 Code；无分类时返回空串。
func CodeOf(err error) Code {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}
