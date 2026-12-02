package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/zyition/corner/internal/feed"
	"github.com/zyition/corner/internal/store"
	"github.com/zyition/corner/internal/text"
)

// maxJSONBody caps every write request: 200 runes plus a few fields is well
// under 4 KiB, and a bound means a malformed client cannot grow the heap.
const maxJSONBody = 4 << 10

// API error codes are stable ASCII so the client can map them to its own
// dictionary. They never carry internal detail.
const (
	codeBadJSON  = "bad_json"
	codeBadBody  = "bad_body"
	codeBadDid   = "bad_did"
	codeBanned   = "banned_text"
	codeNotFound = "not_found"
	codeNotOwner = "not_owner"
	codeTooLarge = "too_large"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code string `json:"code"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code}})
}

// decodeJSON reads a bounded JSON body.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	return json.NewDecoder(r.Body).Decode(dst)
}

// clientDid normalises and validates the device id, or writes the error.
func clientDid(w http.ResponseWriter, raw string) (string, bool) {
	did := strings.ToLower(strings.TrimSpace(raw))
	if !text.ValidDid(did) {
		writeErr(w, http.StatusBadRequest, codeBadDid)
		return "", false
	}
	return did, true
}

// resolveHashid turns a public id into an internal one, or writes the error.
// A malformed id and a missing row are answered identically at the call site.
func (s *Server) resolveHashid(w http.ResponseWriter, hashid string) (int64, bool) {
	id, ok := s.ids.Decode(hashid)
	if !ok {
		// Same answer as "no such post": a different status would tell a
		// prober which of the two it was (DESIGN §8).
		writeErr(w, http.StatusNotFound, codeNotFound)
		return 0, false
	}
	return id, true
}

// mapTextErr converts text-package sentinels into API codes.
func mapTextErr(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, text.ErrBanned):
		writeErr(w, http.StatusForbidden, codeBanned)
	case errors.Is(err, text.ErrTooLong):
		writeErr(w, http.StatusBadRequest, codeTooLarge)
	default:
		writeErr(w, http.StatusBadRequest, codeBadBody)
	}
	return true
}

type postReq struct {
	Body string `json:"body"`
	Nick string `json:"nick"`
	Did  string `json:"did"`
	Lang string `json:"lang"`
}

type postResp struct {
	OK     bool   `json:"ok"`
	HashID string `json:"hashid"`
	// Class is the presentation class list for the new note. The client cannot
	// derive it: that would mean reimplementing Mix64 and the bit layout in JS,
	// and the two would drift. The server is the only source of note classes.
	// The server is also the only source of the live count: the client must
	// not guess it with a local +1, which would drift from the home page's
	// render (deleted rows excluded, same query as home.go). The home page
	// no longer displays the count, but the field stays: it is part of the
	// API contract.
	Class string `json:"cls"`
	// Count is COUNT(*) over live posts, taken after the insert.
	Count int `json:"count"`
}

func (s *Server) apiPost(w http.ResponseWriter, r *http.Request) {
	var req postReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, codeBadJSON)
		return
	}
	did, ok := clientDid(w, req.Did)
	if !ok {
		return
	}

	body, err := text.SanitizeBody(req.Body, text.MaxBodyRunes)
	if mapTextErr(w, err) {
		return
	}
	nick, err := text.SanitizeNick(req.Nick)
	if mapTextErr(w, err) {
		return
	}

	// The filter runs on the cleaned text, so padding tricks cannot hide a word.
	if mapTextErr(w, s.filter.Check(body)) || mapTextErr(w, s.filter.Check(nick)) {
		return
	}

	lang := req.Lang
	if !text.ValidLang(lang) {
		lang = "en"
	}

	id, err := s.store.InsertPost(r.Context(), body, nick, did, lang, s.now().Unix())
	if err != nil {
		s.log.Error("api: insert post", "err", err)
		writeErr(w, http.StatusInternalServerError, codeBadJSON)
		return
	}

	// The count is read after the insert so the response carries the live
	// tally without a re-fetch. Same predicate as the home
	// render (deleted = 0), so the two can never disagree by one.
	count, err := s.store.CountLive(r.Context())
	if err != nil {
		s.log.Error("api: count posts", "err", err)
		writeErr(w, http.StatusInternalServerError, codeBadJSON)
		return
	}

	writeJSON(w, http.StatusCreated, postResp{
		OK:     true,
		HashID: s.ids.Encode(id),
		Class:  feed.ClassFor(id, 0),
		Count:  count,
	})
}

type likeReq struct {
	HashID string `json:"hashid"`
	Did    string `json:"did"`
}

type likeResp struct {
	OK    bool `json:"ok"`
	Likes int  `json:"likes"`
}

func (s *Server) apiLike(w http.ResponseWriter, r *http.Request) {
	var req likeReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, codeBadJSON)
		return
	}
	did, ok := clientDid(w, req.Did)
	if !ok {
		return
	}
	id, ok := s.resolveHashid(w, req.HashID)
	if !ok {
		return
	}

	likes, err := s.store.Like(r.Context(), id, did, s.now().Unix())
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, codeNotFound)
		return
	}
	if err != nil {
		s.log.Error("api: like", "err", err)
		writeErr(w, http.StatusInternalServerError, codeBadJSON)
		return
	}
	writeJSON(w, http.StatusOK, likeResp{OK: true, Likes: likes})
}

func (s *Server) apiUnlike(w http.ResponseWriter, r *http.Request) {
	var req likeReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, codeBadJSON)
		return
	}
	did, ok := clientDid(w, req.Did)
	if !ok {
		return
	}
	id, ok := s.resolveHashid(w, req.HashID)
	if !ok {
		return
	}

	likes, err := s.store.Unlike(r.Context(), id, did)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, codeNotFound)
		return
	}
	if err != nil {
		s.log.Error("api: unlike", "err", err)
		writeErr(w, http.StatusInternalServerError, codeBadJSON)
		return
	}
	writeJSON(w, http.StatusOK, likeResp{OK: true, Likes: likes})
}

type deleteReq struct {
	HashID string `json:"hashid"`
	Did    string `json:"did"`
}

type deleteResp struct {
	OK bool `json:"ok"`
	// Count is COUNT(*) over live posts, taken after the soft delete. Same
	// source of truth as postResp.Count: the client must not guess the new
	// tally with a local -1, which would drift from the home page's render.
	// The home page no longer displays it; the field stays for the contract.
	Count int `json:"count"`
}

func (s *Server) apiDelete(w http.ResponseWriter, r *http.Request) {
	var req deleteReq
	if err := decodeJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, codeBadJSON)
		return
	}
	did, ok := clientDid(w, req.Did)
	if !ok {
		return
	}
	id, ok := s.resolveHashid(w, req.HashID)
	if !ok {
		return
	}

	err := s.store.SoftDelete(r.Context(), id, did)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, codeNotFound)
		return
	case errors.Is(err, store.ErrNotOwner):
		// Same status as a wrong password would be: no hint about who owns it.
		writeErr(w, http.StatusForbidden, codeNotOwner)
		return
	case err != nil:
		s.log.Error("api: delete", "err", err)
		writeErr(w, http.StatusInternalServerError, codeBadJSON)
		return
	}
	// The count is read after the delete so the response carries the live
	// tally without a re-fetch. Same predicate as the home
	// render (deleted = 0), so the two can never disagree by one.
	count, err := s.store.CountLive(r.Context())
	if err != nil {
		s.log.Error("api: count posts", "err", err)
		writeErr(w, http.StatusInternalServerError, codeBadJSON)
		return
	}
	writeJSON(w, http.StatusOK, deleteResp{OK: true, Count: count})
}

type feedbackReq struct {
	Body    string `json:"body"`
	Contact string `json:"contact"`
	Did     string `json:"did"`
}

func (s *Server) apiFeedback(w http.ResponseWriter, r *http.Request) {
	var req feedbackReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, codeBadJSON)
		return
	}
	if _, ok := clientDid(w, req.Did); !ok {
		return
	}

	body, err := text.SanitizeBody(req.Body, text.MaxFeedback)
	if mapTextErr(w, err) {
		return
	}
	contact, err := text.SanitizeContact(req.Contact)
	if mapTextErr(w, err) {
		return
	}

	if _, err := s.store.InsertFeedback(r.Context(), body, contact, time.Now().Unix()); err != nil {
		s.log.Error("api: insert feedback", "err", err)
		writeErr(w, http.StatusInternalServerError, codeBadJSON)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}
