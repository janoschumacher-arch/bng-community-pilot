package portal_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"bngpilot/pc-helper/internal/portal"
)

const thirdRoundID = "33333333-3333-4333-8333-333333333333"

func readSeries(t *testing.T, token, mode, id string, replies ...any) (*portal.SeriesView, error) {
	t.Helper()
	c, finish := seriesServer(t, mode, id, replies...)
	defer finish()
	return c.RoundSeries(context.Background(), token, mode, id)
}

// An integer response represents an HTTP error. Every other value is JSON.
func seriesServer(t *testing.T, mode, id string, replies ...any) (*portal.Client, func()) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1)) - 1
		if n >= len(replies) {
			t.Error("unexpected series request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		want := "/api/client/league/match?mode=" + mode
		if n == 1 {
			want = "/api/client/league/game?id=" + id + "&mode=" + mode
		}
		if r.Method != http.MethodGet || r.RequestURI != want || r.ContentLength != 0 ||
			r.Header.Get("Authorization") != "Bearer "+clientAPITestToken {
			t.Error("unexpected method, target, body or credentials")
		}
		if status, ok := replies[n].(int); ok {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(replies[n]); err != nil {
			t.Error(err)
		}
	}))
	c, err := portal.NewClient(server.URL)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	return c, func() {
		server.Close()
		if int(calls.Load()) != len(replies) {
			t.Errorf("got %d calls, want %d", calls.Load(), len(replies))
		}
	}
}

func openSeries() map[string]any {
	return map[string]any{
		"id": clientAPIMatchID, "match": clientAPIOtherID, "mode": "bng", "kind": "regular",
		"state": "open", "rated": true, "bestOf": 3, "android": 17, "pc": 23,
		"rounds": []any{17, nil},
	}
}

func seriesList(entries ...any) map[string]any {
	return map[string]any{"mode": "bng", "invitations": append([]any{}, entries...)}
}

func TestOpenRoundSeriesReadsOnlyPersonalList(t *testing.T) {
	for _, response := range []any{http.StatusNotFound, seriesList(), seriesList(openSeries())} {
		c, finish := seriesServer(t, "bng", "", response)
		open, err := c.OpenRoundSeries(context.Background(), clientAPITestToken, "bng")
		finish()
		if err != nil || (open == nil) != (response == http.StatusNotFound) {
			t.Fatalf("unexpected legacy or league response: %+v, %v", open, err)
		}
		if list, ok := response.(map[string]any); ok && len(open) != len(list["invitations"].([]any)) {
			t.Fatal("personal list lost a round")
		}
	}
}

func TestRoundSeriesPersonalOpenAndReview(t *testing.T) {
	other := openSeries()
	other["id"], other["match"], other["rounds"] = thirdRoundID, thirdRoundID, []int{}
	s := openSeries()
	for _, id := range []string{clientAPIMatchID, clientAPIOtherID} {
		for _, list := range []any{seriesList(s, other), seriesList(other, s)} {
			got, err := readSeries(t, clientAPITestToken, "bng", id, list)
			want := portal.SeriesView{ID: clientAPIMatchID, MatchID: clientAPIOtherID, Mode: "bng",
				Kind: "regular", State: "open", BestOf: 3, Rated: true, HostWins: 1, Draws: 1}
			if err != nil || got == nil || *got != want {
				t.Fatalf("open series: %+v, %v", got, err)
			}
			raw, err := json.Marshal(got)
			var fields map[string]any
			if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 11 ||
				fields["matchId"] != clientAPIOtherID || fields["guestWins"] != float64(0) || fields["paused"] != false {
				t.Fatal("unexpected desktop data or participant IDs exposed")
			}
		}
	}
	s["state"], s["paused"], s["rounds"] = "review", true, []any{nil, 23}
	got, err := readSeries(t, clientAPITestToken, "bng", clientAPIOtherID, seriesList(s))
	if err != nil || got == nil || !got.Paused || got.State != "review" || got.GuestWins != 1 || got.HostWins != 0 || got.Draws != 1 {
		t.Fatalf("review: %+v, %v", got, err)
	}
}

func TestRoundSeriesClosed(t *testing.T) {
	s := openSeries()
	s["state"], s["winner"], s["rounds"] = "done", 23, []any{23, 17, nil, nil, 23}
	s["kind"], s["rated"] = "friendly", false
	for _, state := range []string{"done", "void"} {
		s["state"] = state
		got, err := readSeries(t, clientAPITestToken, "bng", clientAPIMatchID, seriesList(), s)
		if err != nil || got == nil || got.State != state || got.Rated || got.HostWins != 1 || got.GuestWins != 2 || got.Draws != 2 {
			t.Fatalf("closed series with draws: %+v, %v", got, err)
		}
	}
	s = openSeries()
	s["state"], s["paused"] = "cancelled", true
	got, err := readSeries(t, clientAPITestToken, "bng", clientAPIMatchID, seriesList(), s)
	if err != nil || got == nil || got.State != "cancelled" || !got.Paused || got.HostWins != 1 {
		t.Fatalf("cancelled series: %+v, %v", got, err)
	}
	s["match"], s["mode"], s["kind"], s["bestOf"] = clientAPIMatchID, "roper", "cup", 1
	s["state"], s["winner"], s["rounds"], s["paused"] = "done", nil, []any{nil}, false
	list := seriesList()
	list["mode"] = "roper"
	got, err = readSeries(t, clientAPITestToken, "roper", clientAPIMatchID, list, s)
	if err != nil || got == nil || got.Mode != "roper" || got.Draws != 1 || got.BestOf != 1 || !got.Rated {
		t.Fatalf("draw: %+v, %v", got, err)
	}
}

func TestRoundSeriesRejectsUnprovenOrConflictingRows(t *testing.T) {
	reject := func(replies ...any) {
		t.Helper()
		if v, err := readSeries(t, clientAPITestToken, "bng", clientAPIMatchID, replies...); v != nil || !errors.Is(err, portal.ErrProtocol) {
			t.Fatalf("unverified data: %+v, %v", v, err)
		}
	}
	reject(map[string]any{"mode": "bng"})
	reject(map[string]any{"mode": "roper", "invitations": []any{}})
	for key, value := range map[string]any{
		"match": "bad", "mode": "roper", "state": "done", "bestOf": 2, "kind": "friendly",
		"android": 23, "pc": 0, "paused": nil, "winner": 17, "rounds": []int{17, 17},
	} {
		s := openSeries()
		s[key] = value
		reject(seriesList(s))
	}
	for _, key := range []string{"rated", "match", "rounds", "pc", "android", "state"} {
		s := openSeries()
		delete(s, key)
		reject(seriesList(s))
	}
	s, other := openSeries(), openSeries()
	other["id"], other["match"] = thirdRoundID, clientAPIMatchID
	reject(seriesList(s, other))
	reject(seriesList(other, s))
	reject(seriesList(s, s))
	s["rounds"] = []int{99}
	reject(seriesList(s))
	for _, rounds := range [][]int{{17}, {17, 17, 23}, {23, 23}} {
		s["state"], s["winner"], s["rounds"] = "done", 17, rounds
		reject(seriesList(), s)
	}
	s["rounds"] = []int{17, 17}
	delete(s, "winner")
	reject(seriesList(), s)
	s["winner"], s["id"], s["match"] = 17, thirdRoundID, clientAPIMatchID
	reject(seriesList(), s) // /game cannot resolve a later UUID by its match field.
	s["id"] = clientAPIMatchID
	delete(s, "match") // Public result without proof of participation.
	reject(seriesList(), s)
}

func TestRoundSeriesInputAndHTTPFailures(t *testing.T) {
	for _, args := range [][3]string{
		{"", "bng", clientAPIMatchID}, {"bad\nheader", "bng", clientAPIMatchID},
		{clientAPITestToken, "bng&id=x", clientAPIMatchID}, {clientAPITestToken, "bng", "../game"},
	} {
		if v, err := readSeries(t, args[0], args[1], args[2]); v != nil || !errors.Is(err, portal.ErrProtocol) {
			t.Fatal("invalid request accepted")
		}
	}
	for _, status := range []int{401, 403, 404, 429, 503} {
		for _, replies := range [][]any{{status}, {seriesList(), status}} {
			v, err := readSeries(t, clientAPITestToken, "bng", clientAPIMatchID, replies...)
			var api *portal.APIError
			if v != nil || status == 404 && err != nil || status != 404 && (!errors.As(err, &api) || api.Status != status) {
				t.Fatalf("HTTP %d: %+v, %v", status, v, err)
			}
		}
	}
}

const (
	clientAPITestToken = "fixture-token-not-a-secret"
	clientAPIMatchID   = "11111111-1111-4111-8111-111111111111"
	clientAPIOtherID   = "22222222-2222-4222-8222-222222222222"
)
