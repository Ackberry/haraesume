package resume

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"backend/config"
	"cloud.google.com/go/firestore"
)

func TestFitListContract(t *testing.T) {
	state := NewState()
	resume := "Education Experience Projects Technical Skills test@example.com 555-555-5555 " +
		strings.Repeat("example ", 250) + strings.Repeat("\\resumeItem{Processed 100 requests.}\n", 6)
	state.SetBaseResume(config.AnonymousUserID, resume)
	state.SetJobDescription(config.AnonymousUserID, "No specific qualifications")
	h := NewHandler(state, NewStorage(nil))
	w := httptest.NewRecorder()
	h.AnalyzeFit(w, httptest.NewRequest("POST", "/api/analyze-fit", nil))
	var result map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal(w.Body.String())
	}
	for _, key := range []string{"missing_must_have", "covered_strengths", "required_skills", "preferred_skills", "ats_warnings", "weak_bullets", "top_recommendations"} {
		if items, ok := result[key].([]any); !ok || (key != "top_recommendations" && len(items) > 0) {
			t.Errorf("%s should be an array, got %v", key, result[key])
		}
	}
}

func TestProjectLibrary(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("requires Firestore emulator")
	}
	ctx := context.Background()
	client, err := firestore.NewClient(ctx, "demo-project-library")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	uid := client.Collection("projectLibraries").NewDoc().ID
	h := NewHandler(NewState(), NewStorage(client))
	request := func(user, method, body string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		h.projectsForUser(w, httptest.NewRequest(method, "/api/additional-projects", strings.NewReader(body)), user)
		if w.Code != want {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		return strings.TrimSpace(w.Body.String())
	}
	const empty = `{"projects":[]}`
	const saved = `{"projects":[{"name":"Sample","tech_stack":"Go","bullets":["Built a CLI."],"link":"https://example.org"}]}`
	request(uid, "POST", saved, 200)
	h.state.SetBaseResume(uid, workflowResume)
	if len(h.loadExtraProjects(uid)) != 1 {
		t.Fatal("upload reset selection")
	}
	h = NewHandler(NewState(), NewStorage(client))
	if request(uid, "GET", "", 200) != saved || request(uid+"2", "GET", "", 200) != empty {
		t.Fatal("restart or isolation failed")
	}
	request(uid, "POST", empty, 200)
	request(uid, "POST", `{"projects":null}`, 400)
	if len(h.loadExtraProjects(uid)) != 0 || request(uid, "GET", "", 200) != saved {
		t.Fatal("skip must preserve saved projects")
	}
	request(uid, "POST", `{"projects":[],"clear":true}`, 200)
	if request(uid, "GET", "", 200) != empty {
		t.Fatal("clear failed")
	}
	request(uid, "POST", saved, 200)
	cancel, cancelNow := context.WithCancel(ctx)
	cancelNow()
	w := httptest.NewRecorder()
	h.projectsForUser(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"projects":[],"clear":true}`)).WithContext(cancel), uid)
	if w.Code != 500 || len(h.loadExtraProjects(uid)) != 1 {
		t.Fatal("failed write changed active selection")
	}
}
