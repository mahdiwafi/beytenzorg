package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

func meID(t *testing.T, h http.Handler, tok string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodGet, "/api/auth/me", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("me: %d %v", rec.Code, body)
	}
	id, _ := body["id"].(string)
	if id == "" {
		t.Fatal("me id missing")
	}
	return id
}

func familyCreate(t *testing.T, h http.Handler, tok string) map[string]any {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/family", "", tok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create family: %d %v", rec.Code, body)
	}
	f, _ := body["family"].(map[string]any)
	if f == nil {
		t.Fatalf("family missing: %v", body)
	}
	return f
}

func familyInvite(t *testing.T, h http.Handler, tok string) (string, string) {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/family/invites", "", tok)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite: %d %v", rec.Code, body)
	}
	inv, _ := body["invite"].(map[string]any)
	token, _ := inv["token"].(string)
	path, _ := inv["path"].(string)
	if token == "" || path == "" {
		t.Fatalf("invite missing: %v", body)
	}
	return token, path
}

func acceptFamily(t *testing.T, h http.Handler, tok, token string) map[string]any {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodPost, "/api/family/invites/"+token+"/accept", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("accept invite: %d %v", rec.Code, body)
	}
	f, _ := body["family"].(map[string]any)
	return f
}

func familyMembers(t *testing.T, h http.Handler, tok string) []map[string]any {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodGet, "/api/family", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("get family: %d %v", rec.Code, body)
	}
	f, _ := body["family"].(map[string]any)
	raw, _ := f["members"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, m := range raw {
		out = append(out, m.(map[string]any))
	}
	return out
}

func familyStatus(t *testing.T, h http.Handler, tok string) string {
	t.Helper()
	rec, body := doJSON(t, h, http.MethodGet, "/api/family", "", tok)
	if rec.Code != http.StatusOK {
		t.Fatalf("get family: %d %v", rec.Code, body)
	}
	f, _ := body["family"].(map[string]any)
	s, _ := f["status"].(string)
	return s
}

// AC-R15.1..AC-R15.4 — draft, one-time invite, confirmation, one-family review.
func TestFamily_InviteConfirmSubmitApprove(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "theadmin")
	manager := registerToken(t, h, "manager@example.com", "manager")
	member := registerToken(t, h, "member@example.com", "member")
	memberID := meID(t, h, member)

	f := familyCreate(t, h, manager)
	if got, _ := f["name"].(string); got != "manager's Family" {
		t.Fatalf("family name = %q", got)
	}
	if got, _ := f["status"].(string); got != "draft" {
		t.Fatalf("status = %q", got)
	}

	// A draft with only the leader cannot be submitted (AC-R15.4).
	rec, body := doJSON(t, h, http.MethodPost, "/api/family/submit", "", manager)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("submit empty family: got %d; body=%v", rec.Code, body)
	}

	token, path := familyInvite(t, h, manager)
	if path != "/family/join/"+token {
		t.Fatalf("invite path = %q", path)
	}
	// Public preview names the family without consuming the token.
	rec, body = doJSON(t, h, http.MethodGet, "/api/family/invites/"+token, "", "")
	if rec.Code != http.StatusOK || body["family_name"] != "manager's Family" {
		t.Fatalf("preview: %d %v", rec.Code, body)
	}
	// Signed out cannot accept, and that refusal leaves the token usable.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/family/invites/"+token+"/accept", "", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out accept: got %d", rec.Code)
	}
	acceptFamily(t, h, member, token)
	// The token is single-use.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/family/invites/"+token+"/accept", "", member)
	if rec.Code != http.StatusGone {
		t.Fatalf("reused invite: got %d", rec.Code)
	}
	// A player in one family cannot create another (AC-R15.1).
	rec, _ = doJSON(t, h, http.MethodPost, "/api/family", "", member)
	if rec.Code != http.StatusConflict {
		t.Fatalf("member create family: got %d", rec.Code)
	}
	// The leader cannot accept their own link.
	tok2, _ := familyInvite(t, h, manager)
	rec, _ = doJSON(t, h, http.MethodPost, "/api/family/invites/"+tok2+"/accept", "", manager)
	if rec.Code != http.StatusConflict {
		t.Fatalf("leader accept own invite: got %d", rec.Code)
	}

	rec, body = doJSON(t, h, http.MethodPost, "/api/family/submit", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit family: %d %v", rec.Code, body)
	}
	if got := familyStatus(t, h, manager); got != "pending_review" {
		t.Fatalf("status after submit = %q", got)
	}
	// Invites close during review.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/family/invites", "", manager)
	if rec.Code != http.StatusConflict {
		t.Fatalf("invite while pending: got %d", rec.Code)
	}

	// Only an admin may list/approve. A player gets 403.
	rec, _ = doJSON(t, h, http.MethodGet, "/api/admin/families", "", manager)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("manager admin queue: got %d", rec.Code)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/families", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin queue: %d %v", rec.Code, body)
	}
	fams, _ := body["families"].([]any)
	if len(fams) != 1 {
		t.Fatalf("families = %v", fams)
	}
	fam := fams[0].(map[string]any)
	fid, _ := fam["id"].(string)

	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/families/"+fid+"/approve", "", admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %v", rec.Code, body)
	}
	if got := familyStatus(t, h, manager); got != "active" {
		t.Fatalf("status after approve = %q", got)
	}
	members := familyMembers(t, h, manager)
	active := 0
	for _, m := range members {
		if m["active"] == true {
			active++
		}
	}
	if active != 2 {
		t.Fatalf("active members after approve = %d; %v", active, members)
	}

	// The manager can now register the member, and the audit names the manager.
	seasonID := createSeason(t, h, admin)
	rec, body = doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: %d %v", rec.Code, body)
	}
	eventID, _ := body["id"].(string)
	rec, body = doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", `{"user_id":"`+memberID+`"}`, manager)
	if rec.Code != http.StatusCreated {
		t.Fatalf("manager register member: %d %v", rec.Code, body)
	}
	rv, _ := body["registration"].(map[string]any)
	regID, _ := rv["id"].(string)
	if rv["owner_id"] != memberID {
		t.Fatalf("owner_id = %v, want %s", rv["owner_id"], memberID)
	}
	reg, err := st.GetRegistrationByEventUser(context.Background(), eventID, memberID)
	if err != nil {
		t.Fatal(err)
	}
	if reg.CreatedByUserID != meID(t, h, manager) {
		t.Fatalf("created_by = %q", reg.CreatedByUserID)
	}
	// The member sees the registration as their own.
	rec, body = doJSON(t, h, http.MethodGet, "/api/me/registrations", "", member)
	if rec.Code != http.StatusOK || len(body["registrations"].([]any)) != 1 {
		t.Fatalf("member registrations: %d %v", rec.Code, body)
	}
	// The manager can read the member's QR and cancel the pre-desk row.
	rec, body = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("manager read member reg: %d %v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/cancel", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("manager cancel: %d %v", rec.Code, body)
	}
	// Once the desk confirms, cancellation is refused (AC-R15.6).
	rec, _ = doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", `{"user_id":"`+memberID+`"}`, manager)
	if rec.Code != http.StatusCreated {
		t.Fatalf("re-register after cancel: %d", rec.Code)
	}
	reg, _ = st.GetRegistrationByEventUser(context.Background(), eventID, memberID)
	reg.Status = domain.RegStatusConfirmed
	if err := st.UpdateRegistration(context.Background(), reg); err != nil {
		t.Fatal(err)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/registrations/"+reg.ID+"/cancel", "", manager)
	if rec.Code != http.StatusConflict {
		t.Fatalf("cancel confirmed row: got %d", rec.Code)
	}
}

// AC-R15.2 — generating another link revokes the first, and expiry is checked.
func TestFamily_OneLiveInviteAndExpiry(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "admin")
	manager := registerToken(t, h, "manager@example.com", "manager")
	familyCreate(t, h, manager)
	first, _ := familyInvite(t, h, manager)
	second, _ := familyInvite(t, h, manager)
	rec, _ := doJSON(t, h, http.MethodGet, "/api/family/invites/"+first, "", "")
	if rec.Code != http.StatusGone {
		t.Fatalf("old invite after regenerate: got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodGet, "/api/family/invites/"+second, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("new invite: got %d", rec.Code)
	}

	// Expired link: create one directly with a past expiry, then preview it.
	f, _ := st.GetFamilyByManager(context.Background(), meID(t, h, manager))
	raw := "expired-token-value"
	sum := sha256.Sum256([]byte(raw))
	rec, body := doJSON(t, h, http.MethodPost, "/api/family/invites", "", manager) // revoke the live one through the API
	if rec.Code != http.StatusCreated {
		t.Fatalf("fresh invite: %d %v", rec.Code, body)
	}
	if _, err := st.CreateFamilyInvite(context.Background(), domain.FamilyInvite{
		ID: "expired-invite", FamilyID: f.ID, TokenHash: hex.EncodeToString(sum[:]),
		CreatedAt: time.Now().Add(-48 * time.Hour), ExpiresAt: time.Now().Add(-24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/family/invites/"+raw, "", "")
	if rec.Code != http.StatusGone {
		t.Fatalf("expired preview: got %d %v", rec.Code, body)
	}
	_ = admin
}

// AC-R15.5 — post-approval additions are a family-update review, not a second
// membership approval; rejecting one removes only the pending addition.
func TestFamily_UpdateReview(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "admin")
	manager := registerToken(t, h, "manager@example.com", "manager")
	member := registerToken(t, h, "member@example.com", "member")
	late := registerToken(t, h, "late@example.com", "latejoin")

	familyCreate(t, h, manager)
	tok, _ := familyInvite(t, h, manager)
	acceptFamily(t, h, member, tok)
	_, _ = doJSON(t, h, http.MethodPost, "/api/family/submit", "", manager)
	_, body := doJSON(t, h, http.MethodGet, "/api/admin/families", "", admin)
	fid := body["families"].([]any)[0].(map[string]any)["id"].(string)
	doJSON(t, h, http.MethodPost, "/api/admin/families/"+fid+"/approve", "", admin)

	tok2, _ := familyInvite(t, h, manager)
	acceptFamily(t, h, late, tok2)
	// The new member is pending while the original member stays active.
	members := familyMembers(t, h, manager)
	var lateActive, memberActive bool
	for _, m := range members {
		if m["username"] == "latejoin" {
			lateActive = m["active"] == true
		}
		if m["username"] == "member" {
			memberActive = m["active"] == true
		}
	}
	if lateActive || !memberActive {
		t.Fatalf("before update active flags: late=%v member=%v", lateActive, memberActive)
	}
	if familyStatus(t, h, manager) != "active" {
		t.Fatalf("family should stay active while additions wait")
	}

	rec, body := doJSON(t, h, http.MethodPost, "/api/family/submit-update", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit update: %d %v", rec.Code, body)
	}
	if familyStatus(t, h, manager) != "update_pending" {
		t.Fatalf("status after update submit")
	}

	// Rejecting the update removes only the new member and returns active.
	rec, body = doJSON(t, h, http.MethodPost, "/api/admin/families/"+fid+"/reject", `{"note":"not this one"}`, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("reject update: %d %v", rec.Code, body)
	}
	if familyStatus(t, h, manager) != "active" {
		t.Fatalf("status after update reject")
	}
	members = familyMembers(t, h, manager)
	if len(members) != 2 {
		t.Fatalf("members after update reject = %v", members)
	}
	// The rejected account is free to join another family.
	rec, _ = doJSON(t, h, http.MethodPost, "/api/family", "", late)
	if rec.Code != http.StatusCreated {
		t.Fatalf("rejected addition not freed: got %d", rec.Code)
	}
}

// AC-R15.6 — an unrelated account cannot read or act on a member's registration.
func TestFamily_NonManagerCannotManage(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "admin")
	manager := registerToken(t, h, "manager@example.com", "manager")
	member := registerToken(t, h, "member@example.com", "member")
	other := registerToken(t, h, "other@example.com", "other")
	familyCreate(t, h, manager)
	tok, _ := familyInvite(t, h, manager)
	acceptFamily(t, h, member, tok)
	doJSON(t, h, http.MethodPost, "/api/family/submit", "", manager)
	_, body := doJSON(t, h, http.MethodGet, "/api/admin/families", "", admin)
	fid := body["families"].([]any)[0].(map[string]any)["id"].(string)
	doJSON(t, h, http.MethodPost, "/api/admin/families/"+fid+"/approve", "", admin)

	seasonID := createSeason(t, h, admin)
	_, body = doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	eventID := body["id"].(string)
	memberID := meID(t, h, member)
	rec, body := doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", `{"user_id":"`+memberID+`"}`, manager)
	if rec.Code != http.StatusCreated {
		t.Fatalf("manager register: %d %v", rec.Code, body)
	}
	regID := body["registration"].(map[string]any)["id"].(string)

	rec, _ = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", other)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other read: got %d", rec.Code)
	}
	rec, _ = doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/cancel", "", other)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other cancel: got %d", rec.Code)
	}
	// R1.11 — the Family card hides itself on this code, so the refusal must
	// carry it (a message-only 403 would surface as a red error).
	rec, body = doJSON(t, h, http.MethodGet, "/api/family/registrations", "", member)
	if rec.Code != http.StatusForbidden || body["code"] != "family_manager_only" {
		t.Fatalf("member family registrations: %d %v, want 403 family_manager_only", rec.Code, body["code"])
	}
}

// AC-R15.6 — manager attendance presses use the member's row and record the
// actor, while every window rule still comes from the registration service.
func TestFamily_ManagerAttendanceAudit(t *testing.T) {
	h, st := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "admin")
	manager := registerToken(t, h, "manager@example.com", "manager")
	member := registerToken(t, h, "member@example.com", "member")
	memberID := meID(t, h, member)
	managerID := meID(t, h, manager)
	familyCreate(t, h, manager)
	tok, _ := familyInvite(t, h, manager)
	acceptFamily(t, h, member, tok)
	doJSON(t, h, http.MethodPost, "/api/family/submit", "", manager)
	_, body := doJSON(t, h, http.MethodGet, "/api/admin/families", "", admin)
	fid := body["families"].([]any)[0].(map[string]any)["id"].(string)
	doJSON(t, h, http.MethodPost, "/api/admin/families/"+fid+"/approve", "", admin)

	seasonID := createSeason(t, h, admin)
	evBody := `{"season_id":"` + seasonID + `","name":"Today Cup","date":"` + ts(time.Now()) +
		`","location":"Bandung","price_idr":0,"status":"open","is_rated":false}`
	rec, body := doJSON(t, h, http.MethodPost, "/api/events", evBody, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create today event: %d %v", rec.Code, body)
	}
	eventID := body["id"].(string)
	rec, body = doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register",
		`{"user_id":"`+memberID+`"}`, manager)
	if rec.Code != http.StatusCreated {
		t.Fatalf("manager register: %d %v", rec.Code, body)
	}
	regID := body["registration"].(map[string]any)["id"].(string)

	rec, body = doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/arriving-late", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("manager late: %d %v", rec.Code, body)
	}
	reg, err := st.GetRegistrationByID(context.Background(), regID)
	if err != nil {
		t.Fatal(err)
	}
	if reg.UserID != memberID || reg.AttendanceByUserID != managerID {
		t.Fatalf("late owner=%q actor=%q", reg.UserID, reg.AttendanceByUserID)
	}
	if reg.CheckinMark != domain.MarkArrivingLate {
		t.Fatalf("late mark = %q", reg.CheckinMark)
	}

	rec, body = doJSON(t, h, http.MethodPost, "/api/registrations/"+regID+"/at-desk", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("manager at desk: %d %v", rec.Code, body)
	}
	reg, err = st.GetRegistrationByID(context.Background(), regID)
	if err != nil {
		t.Fatal(err)
	}
	if reg.UserID != memberID || reg.AttendanceByUserID != managerID || reg.AtDeskAt == nil {
		t.Fatalf("at-desk owner=%q actor=%q at=%v", reg.UserID, reg.AttendanceByUserID, reg.AtDeskAt)
	}
}

// AC-R15.8 — leave/remove is immediate while the family is not under review.
func TestFamily_LeaveAndRemoveMembers(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "admin")
	manager := registerToken(t, h, "manager@example.com", "manager")
	m1 := registerToken(t, h, "m1@example.com", "memberone")
	m2 := registerToken(t, h, "m2@example.com", "membertwo")
	outsider := registerToken(t, h, "out@example.com", "outsider")
	m2ID := meID(t, h, m2)
	m1ID := meID(t, h, m1)

	familyCreate(t, h, manager)
	tok, _ := familyInvite(t, h, manager)
	acceptFamily(t, h, m1, tok)
	tok, _ = familyInvite(t, h, manager)
	acceptFamily(t, h, m2, tok)
	rec, body := doJSON(t, h, http.MethodPost, "/api/family/submit", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit: %d %v", rec.Code, body)
	}
	_, body = doJSON(t, h, http.MethodGet, "/api/admin/families", "", admin)
	fid := body["families"].([]any)[0].(map[string]any)["id"].(string)
	if rec, body = doJSON(t, h, http.MethodPost, "/api/admin/families/"+fid+"/approve", "", admin); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %v", rec.Code, body)
	}

	// Give the member a registration so removal's loss of manager coverage is
	// observable: the manager may read it before removal, never after.
	seasonID := createSeason(t, h, admin)
	rec, body = doJSON(t, h, http.MethodPost, "/api/events", eventBody(seasonID, "open", ""), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create event: %d %v", rec.Code, body)
	}
	eventID := body["id"].(string)
	rec, body = doJSON(t, h, http.MethodPost, "/api/events/"+eventID+"/register", `{"user_id":"`+m2ID+`"}`, manager)
	if rec.Code != http.StatusCreated {
		t.Fatalf("manager register member: %d %v", rec.Code, body)
	}
	regID := body["registration"].(map[string]any)["id"].(string)
	if rec, body = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", manager); rec.Code != http.StatusOK {
		t.Fatalf("manager read before removal: %d %v", rec.Code, body)
	}

	// A non-manager cannot use the manager's remove route.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/family/members/"+m1ID, "", outsider)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Fatalf("outsider remove: got %d", rec.Code)
	}
	// The manager cannot remove the leader; the leader leaves instead.
	rec, _ = doJSON(t, h, http.MethodDelete, "/api/family/members/"+meID(t, h, manager), "", manager)
	if rec.Code != http.StatusConflict {
		t.Fatalf("remove leader: got %d", rec.Code)
	}

	// The manager removes one member. The family and the other member stay.
	rec, body = doJSON(t, h, http.MethodDelete, "/api/family/members/"+m2ID, "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("manager remove member: %d %v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/family", "", m2)
	if rec.Code != http.StatusOK || body["family"] != nil {
		t.Fatalf("removed member family: %d %v", rec.Code, body)
	}
	// Manager coverage ended; the registration is still the member's own.
	if rec, body = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", manager); rec.Code != http.StatusNotFound {
		t.Fatalf("manager read after removal: %d %v", rec.Code, body)
	}
	if rec, body = doJSON(t, h, http.MethodGet, "/api/me/registrations/"+regID, "", m2); rec.Code != http.StatusOK {
		t.Fatalf("member own registration after removal: %d %v", rec.Code, body)
	}
	if got := familyStatus(t, h, manager); got != "active" {
		t.Fatalf("family status after remove = %q", got)
	}
	members := familyMembers(t, h, manager)
	if len(members) != 2 {
		t.Fatalf("members after remove = %v", members)
	}

	// A member may leave; only their membership goes.
	rec, body = doJSON(t, h, http.MethodDelete, "/api/family/membership", "", m1)
	if rec.Code != http.StatusOK {
		t.Fatalf("member leave: %d %v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/family", "", m1)
	if rec.Code != http.StatusOK || body["family"] != nil {
		t.Fatalf("left member family: %d %v", rec.Code, body)
	}
	if got := familyStatus(t, h, manager); got != "active" {
		t.Fatalf("family status after member leave = %q", got)
	}
	if rec, _ = doJSON(t, h, http.MethodPost, "/api/family", "", m1); rec.Code != http.StatusCreated {
		t.Fatalf("left member create family: got %d", rec.Code)
	}

	// The leader leaving disbands the family for everyone.
	rec, body = doJSON(t, h, http.MethodDelete, "/api/family/membership", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("leader leave: %d %v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/family", "", manager)
	if rec.Code != http.StatusOK || body["family"] != nil {
		t.Fatalf("leader family after leave: %d %v", rec.Code, body)
	}
	if rec, _ = doJSON(t, h, http.MethodPost, "/api/family", "", m2); rec.Code != http.StatusCreated {
		t.Fatalf("freed member create family: got %d", rec.Code)
	}
}

// AC-R15.8 — a non-leader cannot leave or be removed mid-review; the leader's
// leave withdraws the review by disbanding.
func TestFamily_LeaveFrozenDuringReview(t *testing.T) {
	h, _ := newApp(t)
	admin := registerToken(t, h, "admin@example.com", "admin")
	manager := registerToken(t, h, "manager@example.com", "manager")
	member := registerToken(t, h, "member@example.com", "member")
	memberID := meID(t, h, member)

	familyCreate(t, h, manager)
	tok, _ := familyInvite(t, h, manager)
	acceptFamily(t, h, member, tok)
	doJSON(t, h, http.MethodPost, "/api/family/submit", "", manager)

	rec, body := doJSON(t, h, http.MethodDelete, "/api/family/membership", "", member)
	if rec.Code != http.StatusConflict {
		t.Fatalf("member leave pending review: %d %v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodDelete, "/api/family/members/"+memberID, "", manager)
	if rec.Code != http.StatusConflict {
		t.Fatalf("manager remove pending review: %d %v", rec.Code, body)
	}
	if got := familyStatus(t, h, manager); got != "pending_review" {
		t.Fatalf("status after refused leave = %q", got)
	}

	// The leader can withdraw the request by leaving.
	rec, body = doJSON(t, h, http.MethodDelete, "/api/family/membership", "", manager)
	if rec.Code != http.StatusOK {
		t.Fatalf("leader leave pending review: %d %v", rec.Code, body)
	}
	rec, body = doJSON(t, h, http.MethodGet, "/api/admin/families", "", admin)
	if rec.Code != http.StatusOK || len(body["families"].([]any)) != 0 {
		t.Fatalf("admin queue after withdrawal: %d %v", rec.Code, body)
	}
	if rec, _ = doJSON(t, h, http.MethodPost, "/api/family", "", member); rec.Code != http.StatusCreated {
		t.Fatalf("member freed after withdrawal: got %d", rec.Code)
	}
}
