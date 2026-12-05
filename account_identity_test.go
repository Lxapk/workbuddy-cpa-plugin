package main

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// jwtFor builds an unsigned token whose payload carries the given claims.
// The signature is irrelevant: the plugin only ever reads the payload.
func jwtFor(t *testing.T, claims map[string]any) string {
	t.Helper()
	payload, errMarshal := json.Marshal(claims)
	if errMarshal != nil {
		t.Fatalf("marshal claims: %v", errMarshal)
	}
	enc := base64.RawURLEncoding.EncodeToString(payload)
	return "eyJhbGciOiJSUzI1NiJ9." + enc + ".sig"
}

// 国内版用手机号登录，昵称在 nickname 里。
func TestAccountIdentityDomesticPhone(t *testing.T) {
	creds := &workBuddyCredentials{
		Domain: "www.codebuddy.cn",
		AccessToken: jwtFor(t, map[string]any{
			"nickname":           "Black Hawk",
			"preferred_username": "13812341234",
		}),
	}
	if got := accountDisplayName(creds); got != "Black Hawk" {
		t.Errorf("displayName = %q, want Black Hawk", got)
	}
	if got := accountContact(creds); got != "138******34" {
		t.Errorf("contact = %q, want a masked phone", got)
	}
}

// 国际版用邮箱登录，姓名拆在 given_name / family_name。
func TestAccountIdentityGlobalEmail(t *testing.T) {
	creds := &workBuddyCredentials{
		Domain: "www.workbuddy.ai",
		AccessToken: jwtFor(t, map[string]any{
			"name":               "qingjiu yuan",
			"given_name":         "qingjiu",
			"family_name":        "yuan",
			"email":              "qjiu@example.com",
			"preferred_username": "qjiu@example.com",
		}),
	}
	if got := accountDisplayName(creds); got != "qingjiu yuan" {
		t.Errorf("displayName = %q, want qingjiu yuan", got)
	}
	got := accountContact(creds)
	if !strings.HasPrefix(got, "qj") || !strings.HasSuffix(got, "@example.com") {
		t.Errorf("contact = %q, want the local part masked and the domain kept", got)
	}
	if strings.Contains(got, "qjiu") {
		t.Errorf("contact = %q, local part must not appear in full", got)
	}
}

// 没有 name 时用 given+family 拼；再没有就退回 nickname。
func TestAccountDisplayNameFallbacks(t *testing.T) {
	cases := []struct {
		name   string
		claims map[string]any
		want   string
	}{
		{"name 优先", map[string]any{"name": "Full", "given_name": "G", "family_name": "F"}, "Full"},
		{"given+family", map[string]any{"given_name": "G", "family_name": "F"}, "G F"},
		{"只有 given", map[string]any{"given_name": "G"}, "G"},
		{"只有 family", map[string]any{"family_name": "F"}, "F"},
		{"nickname", map[string]any{"nickname": "Nick"}, "Nick"},
		{"什么都没有", map[string]any{}, ""},
	}
	for _, c := range cases {
		creds := &workBuddyCredentials{Domain: "www.workbuddy.ai", AccessToken: jwtFor(t, c.claims)}
		if got := accountDisplayName(creds); got != c.want {
			t.Errorf("[%s] = %q, want %q", c.name, got, c.want)
		}
	}
}

// 凭据文件里的 nickname 优先于 token（旧版本已经解析过它）。
func TestAccountDisplayNamePrefersCredentialNickname(t *testing.T) {
	creds := &workBuddyCredentials{
		Domain:      "www.codebuddy.cn",
		Nickname:    "From File",
		AccessToken: jwtFor(t, map[string]any{"name": "From Token"}),
	}
	if got := accountDisplayName(creds); got != "From File" {
		t.Errorf("displayName = %q, want the credential file value", got)
	}
}

// 脱敏规则：邮箱保留前两位与域名，手机保留前三后二。
func TestMaskContact(t *testing.T) {
	cases := map[string]string{
		"qjiu@example.com": "qj**@example.com",
		"a@example.com":    "*@example.com",
		"ab@example.com":   "a*@example.com",
		"13812341234":      "138******34",
		"12345":            "*****",
		"":                 "",
	}
	for in, want := range cases {
		if got := maskContact(in); got != want {
			t.Errorf("maskContact(%q) = %q, want %q", in, got, want)
		}
	}
}

// 没有任何身份信息时不能崩、不能返回伪值。
func TestAccountIdentityEmptyToken(t *testing.T) {
	creds := &workBuddyCredentials{Domain: "www.workbuddy.ai"}
	if got := accountDisplayName(creds); got != "" {
		t.Errorf("displayName = %q, want empty", got)
	}
	if got := accountContact(creds); got != "" {
		t.Errorf("contact = %q, want empty", got)
	}
	if got := accountDisplayName(nil); got != "" {
		t.Errorf("nil creds displayName = %q", got)
	}
	if got := accountContact(nil); got != "" {
		t.Errorf("nil creds contact = %q", got)
	}
}

// 文件名用未脱敏的登录标识：手机号 / 邮箱。
//
// 脱敏在这里反而是错的：文件名是为了让人一眼认出是哪个账号，
// 而两个账号脱敏后可能都是 17******56 这种同形串。面板上仍然只显示脱敏形式。
func TestAuthFileNameUsesSignInIdentity(t *testing.T) {
	cases := []struct {
		name   string
		domain string
		claims map[string]any
		want   string
	}{
		{
			name:   "国内用手机号",
			domain: "www.codebuddy.cn",
			claims: map[string]any{"phone_number": "17612345678", "nickname": "Black Hawk"},
			want:   "17612345678",
		},
		{
			name:   "国际用邮箱",
			domain: "www.workbuddy.ai",
			claims: map[string]any{"email": "yuanqjiu@gmail.com", "name": "qingjiu yuan"},
			want:   "yuanqjiu@gmail.com",
		},
		{
			name:   "国际无 email 时用 preferred_username",
			domain: "www.workbuddy.ai",
			claims: map[string]any{"preferred_username": "a@b.com"},
			want:   "a@b.com",
		},
		{
			name:   "国内带 +86 前缀",
			domain: "www.codebuddy.cn",
			claims: map[string]any{"phone_number": "+8617612345678"},
			want:   "+8617612345678",
		},
	}
	for _, c := range cases {
		creds := &workBuddyCredentials{UID: "uid-1", Domain: c.domain, AccessToken: jwtFor(t, c.claims)}
		if got := authFileNameIdent(creds, creds.UID); got != c.want {
			t.Errorf("[%s] 文件名标识 = %q, want %q", c.name, got, c.want)
		}
	}
}

// 取不到手机号/邮箱时退回 uid，不能生成空名或同一堆同名文件。
func TestAuthFileNameFallsBackToUID(t *testing.T) {
	creds := &workBuddyCredentials{
		UID:         "3b3efc50-e9c6-4b65-851e-9353de7478db",
		Domain:      "www.codebuddy.cn",
		AccessToken: jwtFor(t, map[string]any{"sub": "x"}),
	}
	if got := authFileNameIdent(creds, creds.UID); got != creds.UID {
		t.Errorf("回退标识 = %q, want uid %q", got, creds.UID)
	}
	if got := authFileNameIdent(nil, "u-9"); got != "u-9" {
		t.Errorf("nil creds 应回退 uid，got %q", got)
	}
}

// 文件名变更不得影响凭据 ID：模型缓存、签到映射都建在 ID 上。
func TestAuthFileNameDoesNotChangeCredentialID(t *testing.T) {
	creds := &workBuddyCredentials{
		UID:         "uid-abc",
		Domain:      "www.codebuddy.cn",
		AccessToken: jwtFor(t, map[string]any{"phone_number": "17612345678"}),
	}
	auth := workBuddyAuthData(creds)
	if auth.ID != "uid-abc" {
		t.Errorf("AuthData.ID = %q, want uid-abc（ID 必须保持稳定）", auth.ID)
	}
	if !strings.Contains(auth.FileName, "17612345678") {
		t.Errorf("FileName = %q，应包含手机号", auth.FileName)
	}
	if !strings.HasSuffix(auth.FileName, ".json") {
		t.Errorf("FileName = %q，必须以 .json 结尾", auth.FileName)
	}
	if strings.ContainsAny(auth.FileName, " \\/:*?\"<>|") {
		t.Errorf("FileName = %q 含非法字符", auth.FileName)
	}
}

// 邮箱里的 @ 必须保留在文件名里，不能被清洗成 _。
//
// 清洗规则把 @ 换成了 _，结果国际账号的文件名是 codebuddy-yuanqjiu_gmail.com.json,
// 邮箱读不出来，按登录方式命名的意义就丢了。@ 和 + 在各平台都是合法文件名字符。
func TestSanitizeIDKeepsEmailReadable(t *testing.T) {
	cases := map[string]string{
		"yuanqjiu@gmail.com": "yuanqjiu@gmail.com",
		"+8617612345678":     "+8617612345678",
		"17612345678":        "17612345678",
		"a b/c":              "a_b_c",
		"uid-abc_1.2":        "uid-abc_1.2",
	}
	for in, want := range cases {
		if got := sanitizeID(in); got != want {
			t.Errorf("sanitizeID(%q) = %q, want %q", in, got, want)
		}
	}
}
