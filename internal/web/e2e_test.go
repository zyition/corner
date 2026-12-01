package web

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zyition/corner/internal/config"
	"github.com/zyition/corner/internal/ids"
	"github.com/zyition/corner/internal/store"
)

var templateBlockRE = regexp.MustCompile(`(?s)<template.*?</template>`)

// realServer wires the actual SQLite store, so these tests exercise the same
// path a browser does: real did comparison, real soft delete, real queries.
func realServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "e2e.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := config.Config{
		BaseURL:     "https://corner.test",
		HashidsSalt: "test-salt-1234",
		DisplayTZ:   time.UTC,
		Dev:         true,
	}
	codec, err := ids.New(cfg.HashidsSalt)
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, Deps{
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store: st,
		IDs:   codec,
		Now:   func() time.Time { return fixedNow },
	})
	return s, st
}

// The reported bug in one test: a sentence written by this browser must be
// deletable by this browser, through the HTTP API, with the same did.
func TestPostThenDeleteWithSameDid(t *testing.T) {
	s, _ := realServer(t)
	const did = "123e4567-e89b-42d3-a456-426614174000"
	const body = "a sentence that must be deletable"

	w := postJSON(t, s, "/api/post", `{"body":"`+body+`","did":"`+did+`"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("post = %d %s", w.Code, w.Body.String())
	}
	var created struct {
		HashID string `json:"hashid"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("post json: %v", err)
	}
	if created.HashID == "" {
		t.Fatal("post returned no hashid")
	}

	if !strings.Contains(get(t, s, "/history", nil).Body.String(), body) {
		t.Fatal("posted sentence is not on /history")
	}

	w = postJSON(t, s, "/api/delete", `{"hashid":"`+created.HashID+`","did":"`+did+`"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete with the writing did = %d %s (want 200)", w.Code, w.Body.String())
	}

	if strings.Contains(get(t, s, "/history", nil).Body.String(), body) {
		t.Fatal("deleted sentence is still on /history")
	}
	if w := get(t, s, "/p/"+created.HashID, nil); w.Code != http.StatusNotFound {
		t.Errorf("permalink of a deleted sentence = %d, want 404", w.Code)
	}

	// Deleting twice is not an error the user should ever see twice.
	if w := postJSON(t, s, "/api/delete", `{"hashid":"`+created.HashID+`","did":"`+did+`"}`, nil); w.Code != http.StatusNotFound {
		t.Errorf("second delete = %d, want 404", w.Code)
	}
}

// A seed row belongs to nobody: the client must never be offered the control,
// and the server must refuse even if it is forced.
func TestSeedPostCannotBeDeleted(t *testing.T) {
	s, _ := realServer(t)

	// Seed post #1, whatever its hashid turns out to be.
	seedHash := s.ids.Encode(1)
	w := postJSON(t, s, "/api/delete", `{"hashid":"`+seedHash+`","did":"123e4567-e89b-42d3-a456-426614174000"}`, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("delete of a seed row = %d, want 403", w.Code)
	}

	if !strings.Contains(w.Body.String(), "not_owner") {
		t.Fatalf("error code = %s, want not_owner", w.Body.String())
	}
}

// Regression guard for A1: no delete control may exist in server-rendered
// markup. The client builds it from <template id="tpl-del"> only after it has
// checked localStorage.
func TestNoDeleteButtonInMarkup(t *testing.T) {
	s, _ := realServer(t)
	page := get(t, s, "/", nil).Body.String()

	if !strings.Contains(page, `id="tpl-del"`) {
		t.Fatal("the delete-button template is missing")
	}
	// The only copy of the control lives inside <template>; strip it and the
	// cards must be clean.
	if withCards := templateBlockRE.ReplaceAllString(page, ""); strings.Contains(withCards, `class="del"`) {
		t.Error(`a card in the rendered markup contains a delete button (class="del")`)
	}
}

// Same for the permalink page, which renders a single card.
func TestNoDeleteButtonOnPermalink(t *testing.T) {
	s, _ := realServer(t)
	id, ok := s.ids.Decode(s.ids.Encode(1))
	if !ok || id != 1 {
		t.Fatalf("ids roundtrip: %d %v", id, ok)
	}
	page := templateBlockRE.ReplaceAllString(get(t, s, "/p/"+s.ids.Encode(1), nil).Body.String(), "")
	if strings.Contains(page, `class="del"`) {
		t.Error("permalink markup contains a delete button")
	}
}
