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
