package main

import (
	"net/http"
	"testing"
)

// TestGatewayFlatErrorShapeIsParsed pins the fix for a real mis-classification.
//
// The WorkBuddy gateway answers its own rejections in a flat shape:
//
//	{"code":11140,"msg":"request illegal"}
//
// classifyUpstream only read {"error":{...}} and fell back to the *raw body* as
// the message. Phrase matching then saw the literal JSON text, so a
// request-shape rejection was classified as an authentication failure — the one
// class that retires an account. These cases must all read as content failures,
// which is what keeps them from parking credentials.
func TestGatewayFlatErrorShapeIsParsed(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"flat msg + numeric code", http.StatusForbidden, `{"code":11140,"msg":"request illegal"}`, "request illegal"},
		{"flat msg + string code", http.StatusBadRequest, `{"code":"11128","msg":"first message is not system prompt"}`, "first message is not system prompt"},
		{"openai-shaped error", http.StatusForbidden, `{"error":{"message":"request illegal","code":"11140"}}`, "request illegal"},
		{"bare text body", http.StatusForbidden, `request illegal`, "request illegal"},
	}
	for _, c := range cases {
		upErr := classifyUpstream(c.status, []byte(c.body))
		if upErr.Message != c.want {
			t.Errorf("[%s] message = %q, want %q", c.name, upErr.Message, c.want)
		}
		if !isRequestContentFailure(upErr.Message) {
			t.Errorf("[%s] %q 必须识别为内容失败，否则会停用账号", c.name, upErr.Message)
		}
	}
}

// TestIllegalDoesNotRetireAccount walks the real reporting path, because the
// classification alone is not proof: reportExecutorFailure is what decides
// whether a credential gets parked.
func TestIllegalDoesNotRetireAccount(t *testing.T) {
	resetState()
	creds := &workBuddyCredentials{
		UID:         "uid-illegal",
		AccessToken: "tok",
		Domain:      "www.workbuddy.ai",
	}
	state.pool.success(workBuddyProviderKey, creds.UID)

	for _, body := range [][]byte{
		[]byte(`{"code":11140,"msg":"request illegal"}`),
		[]byte(`{"code":11128,"msg":"first message is not system prompt"}`),
	} {
		reportExecutorFailure(creds, creds.UID, "deepseek-v4.1-flash", http.StatusForbidden, body)
		lane, found := state.pool.findAccountKeyedCopy(creds.UID, "")
		if found && lane.Disabled {
			t.Fatalf("请求格式类失败不得停用账号；body=%s", body)
		}
	}
}

// TestMessageRoleContentPhrases guards the wording that arrives when the leading
// role is not literally "system", which was previously unrecognised and counted
// as a credential failure.
func TestMessageRoleContentPhrases(t *testing.T) {
	for _, msg := range []string{
		"first message is not system prompt",
		"Illegal API invocation from an unapproved channel",
		"request illegal",
	} {
		if !isRequestContentFailure(msg) {
			t.Errorf("%q 应归类为内容失败", msg)
		}
	}
}
