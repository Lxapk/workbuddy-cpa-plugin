package main

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v7/sdk/pluginapi"
)

// handleUsage ports V1/o.r()'s book-keeping into CPA's UsagePlugin hook.
//
// CPA calls this after every completed request with a fully populated
// UsageRecord, which is a richer version of what the app tracked, so the
// counters line up with the management status page.
func handleUsage(request []byte) ([]byte, error) {
	var rec pluginapi.UsageRecord
	if len(request) > 0 {
		if errUnmarshal := json.Unmarshal(request, &rec); errUnmarshal != nil {
			return nil, errUnmarshal
		}
	}

	provider := strings.ToLower(strings.TrimSpace(rec.Provider))
	model := rec.Model
	if model == "" {
		model = rec.Alias
	}

	// Only this plugin's own traffic belongs in the call list.
	//
	// This hook is CPA-wide: it fires for every request the host handles, so the panel
	// was showing other providers' calls — grok, gpt-oss and whatever else is configured
	// — alongside the WorkBuddy accounts. A row from another provider has no account in
	// this pool, no credit figure, and its failures say nothing about these credentials.
	// Filtering at the entry means they never reach the counters, the pool or the list.
	if !isWorkBuddyRecord(provider) {
		return okEnvelope(map[string]any{})
	}
	// Provider is not decisive on its own: routing falls back to the default provider for
	// a model with no "provider/" prefix, so another provider's call arrives labelled as
	// this one's. The model id decides.
	if catalogueLoaded() && !ownsModel(model) {
		return okEnvelope(map[string]any{})
	}

	// A caller hanging up is dropped before anything is written or counted.
	//
	// CPA calls this hook after every request — including ones the client abandoned — and
	// passes the failure detail through. The response interceptor never runs for an
	// abandoned call and the executor's own report is guarded, so this was the remaining
	// path: the record appeared in the panel and the failure was handed to the pool,
	// which would bench an account that had been answering perfectly well until someone
	// pressed stop.
	if rec.Failed && isClientAbortFailure(rec.Failure.StatusCode, rec.Failure.Body) {
		return okEnvelope(map[string]any{})
	}

	// Resolve the credential to the uid the account table shows.
	//
	// CPA reports a runtime auth index in AuthIndex ("dd31101e56ffca3d"), which is
	// not the uid the panel lists. Using it verbatim put that opaque index in the
	// call log's account column — and because the pool keys lanes on this value,
	// it also split one account into two lanes. AuthID is the credential id;
	// canonicalUID maps either spelling onto the account's own uid.
	uid := firstNonEmpty(strings.TrimSpace(rec.AuthID), strings.TrimSpace(rec.AuthIndex))
	uid = canonicalUID(uid)

	if provider != "" && uid != "" {
		if rec.Failed {
			kind := failureTransient
			if rec.Failure.StatusCode > 0 {
				kind = classifyUpstream(rec.Failure.StatusCode, []byte(rec.Failure.Body)).Kind
			}
			// A malformed request is not a credential problem; see
			// reportExecutorFailure.
			if !isRequestContentFailure(rec.Failure.Body) {
				state.pool.failureForModel(provider, uid, rec.Model, kind, rec.Failure.Body, state.settings.get(), false)
			}
		} else {
			state.pool.success(provider, uid)
		}
	}

	statusCode := 200
	errText := ""
	if rec.Failed {
		statusCode = rec.Failure.StatusCode
		if statusCode == 0 {
			statusCode = 500
		}
		errText = rec.Failure.Body
	}

	started := rec.RequestedAt
	if started.IsZero() {
		started = time.Now().Add(-rec.Latency)
	}

	state.log.add(callRecord{
		ProviderID: provider,
		// Same reason as the intercept path: the realm has to be resolved from
		// the credential, because provider is a constant for both realms.
		Variant:          resolveAccountVariant(uid, ""),
		UID:              uid,
		Model:            model,
		RequestedModel:   model,
		Stream:           rec.Stream,
		StatusCode:       statusCode,
		PromptTokens:     rec.Detail.InputTokens,
		CompletionTokens: rec.Detail.OutputTokens,
		TotalTokens:      rec.Detail.TotalTokens,
		LatencyMillis:    rec.Latency.Milliseconds(),
		Error:            errText,
		StartedAt:        started,
	})

	return okEnvelope(map[string]any{})
}
