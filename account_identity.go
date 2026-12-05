package main

import "strings"

// Account identity shown in the panel: a display name plus the contact the
// account signed in with.
//
// Why parse the token instead of reading the credential file
//
// The auth file has `nickname` and `display_name`, but in practice both come
// back empty (display_name is the fixed product string "WorkBuddy"). The real
// values live in the access token's JWT claims, which the plugin never read —
// it only ever pulled `uid`/`tenant_id` out of them. So the panel showed a uid
// fragment while the actual name sat unused in the token.
//
// The two realms populate different claims:
//
//	domestic (codebuddy.cn):    preferred_username = phone, nickname = display name
//	international (workbuddy.ai): name = full name, email = address,
//	                              given_name/family_name = split name
//
// Hence the per-claim fallback order below rather than a single key.

// accountDisplayName resolves the primary line of the account row.
//
// Falls back to the nickname the credential file carried, then to nothing —
// callers decide what to show when it is empty (uid fragment).
func accountDisplayName(creds *workBuddyCredentials) string {
	if creds == nil {
		return ""
	}
	if name := strings.TrimSpace(creds.Nickname); name != "" {
		return name
	}
	// Full name first: the international realm exposes `name` outright.
	if name := strings.TrimSpace(jwtClaim(creds.AccessToken, "name")); name != "" {
		return name
	}
	// Split name, joined the way a person writes it.
	given := strings.TrimSpace(jwtClaim(creds.AccessToken, "given_name"))
	family := strings.TrimSpace(jwtClaim(creds.AccessToken, "family_name"))
	switch {
	case given != "" && family != "":
		return given + " " + family
	case given != "":
		return given
	case family != "":
		return family
	}
	return strings.TrimSpace(jwtClaim(creds.AccessToken, "nickname", "preferred_username"))
}

// accountContact resolves the secondary line: the phone for the domestic realm,
// the email for the international one.
//
// The realm is decided the same way the router decides it, so a credential whose
// domain says one thing and whose token says another cannot produce a contact
// that belongs to the wrong side.
func accountContact(creds *workBuddyCredentials) string {
	if creds == nil {
		return ""
	}
	phone := jwtClaim(creds.AccessToken, "phone_number", "phoneNumber", "mobile")
	email := jwtClaim(creds.AccessToken, "email")
	login := jwtClaim(creds.AccessToken, "preferred_username")

	if variantForCredentials(creds) == variantAi {
		// International signs in with an email address.
		if email != "" {
			return maskContact(email)
		}
		if looksLikeEmail(login) {
			return maskContact(login)
		}
		if phone != "" {
			return maskContact(phone)
		}
		return ""
	}
	// Domestic signs in with a phone number; some tenants use an email instead.
	if phone != "" {
		return maskContact(phone)
	}
	if login != "" {
		return maskContact(login)
	}
	if email != "" {
		return maskContact(email)
	}
	return ""
}

// maskContact hides the middle of a phone number or the local part of an email.
//
// The panel is often screenshotted when asking for help, and an account list is
// exactly where a leaked number or address does damage. Enough is left visible
// to tell two accounts apart.
func maskContact(value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return ""
	}
	if looksLikeEmail(v) {
		at := strings.LastIndex(v, "@")
		local, domain := v[:at], v[at:]
		switch {
		case len(local) <= 1:
			return "*" + domain
		case len(local) == 2:
			return local[:1] + "*" + domain
		default:
			return local[:2] + strings.Repeat("*", len(local)-2) + domain
		}
	}
	// Phone (or any all-digit login): keep the first three and last two.
	digits := v
	if len(digits) <= 5 {
		return strings.Repeat("*", len(digits))
	}
	return digits[:3] + strings.Repeat("*", len(digits)-5) + digits[len(digits)-2:]
}

func looksLikeEmail(value string) bool {
	at := strings.LastIndex(value, "@")
	return at > 0 && at < len(value)-1 && strings.Contains(value[at+1:], ".")
}

// accountFileIdent returns the unmasked sign-in identifier used to name the
// credential file: the phone number for the domestic realm, the email address for
// the international one.
//
// Unmasked on purpose, unlike accountContact. This value is a filename, not
// something rendered on screen — masking it would leave every account with the
// same `17******56` shape and defeat the point of naming the file after the
// account. The panel still only ever shows the masked form.
//
// Empty when the token carries neither, in which case the caller keeps the uid
// naming: a readable-but-wrong name is worse than an opaque one that is at least
// unique.
func accountFileIdent(creds *workBuddyCredentials) string {
	if creds == nil {
		return ""
	}
	phone := strings.TrimSpace(jwtClaim(creds.AccessToken, "phone_number", "phoneNumber", "mobile"))
	email := strings.TrimSpace(jwtClaim(creds.AccessToken, "email"))
	login := strings.TrimSpace(jwtClaim(creds.AccessToken, "preferred_username"))

	if variantForCredentials(creds) == variantAi {
		if looksLikeEmail(email) {
			return email
		}
		if looksLikeEmail(login) {
			return login
		}
		return phone
	}
	if isDigits(phone) {
		return phone
	}
	// The domestic realm puts the phone number in preferred_username rather than in
	// a phone claim — verified against a live token: phone_number is absent and
	// preferred_username carries the number. Without this the file fell back to the
	// uid for every domestic account.
	if isDigits(login) {
		return strings.TrimPrefix(login, "+")
	}
	// Some domestic tenants sign in with an address rather than a number.
	if looksLikeEmail(login) {
		return login
	}
	if looksLikeEmail(email) {
		return email
	}
	return ""
}

// isDigits reports whether s is a plain decimal run, optionally prefixed with "+".
// Used to tell a phone number apart from a stray claim that happens to be present.
func isDigits(s string) bool {
	trimmed := strings.TrimPrefix(strings.TrimSpace(s), "+")
	if trimmed == "" {
		return false
	}
	for _, r := range trimmed {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
