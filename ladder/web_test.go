package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWebPages(t *testing.T) {
	store := newTestStore(t)
	config := &Config{Timezone: "Europe/Helsinki", Ladder: testSettings(Format{"m", 3})}

	a := Bot{Name: "alpha", Image: "img", Commit: "0123456789abcdef"}
	b := Bot{Name: "beta", Image: "img", Commit: "b"}
	c := Bot{Name: "gamma", Image: "img", Commit: "c"}
	match, _ := store.RecordMatch(MatchInfo{}, fakeResult("m", []Bot{a, b, c}, []uint{5, 3, 0}, []BotStatus{Finished, Finished, Crashed}))
	store.RecordBuild(&Build{Team: "alpha", Tag: "v1", Commit: "0123456789abcdef", Status: BuildOK}, "build output")
	store.SavePoolState(&PoolState{Teams: []TeamState{{Team: Team{Name: "Alpha Ünï 蜂", ID: "alpha", Repo: "https://example.com/alpha", Members: []string{"x"}}, Bot: &a}}})

	web, err := NewWeb(config, store)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(web.Handler())
	defer server.Close()

	get := func(path string, status int, contains ...string) {
		t.Helper()
		res, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != status {
			t.Errorf("%s: expected status %d, got %d", path, status, res.StatusCode)
		}
		for _, s := range contains {
			if !strings.Contains(string(body), s) {
				t.Errorf("%s: expected %q in:\n%s", path, s, body)
			}
		}
	}

	id := func(i int64) string { return strconv.FormatInt(i, 10) }

	get("/", 200, "Alpha Ünï 蜂", `href="/teams/alpha"`, "v1 (01234567)", "Head to head", "100%", "<h2>3 players</h2>", "Status: not playing.", "Rating&nbsp;<span class=\"formula\">(μ − 2σ)</span>")
	get("/runs", 404)
	get("/matches", 200, "1st</span> Alpha Ünï 蜂", "3rd</span> gamma")
	get("/matches?team=gamma", 200, "gamma")
	get("/matches?team=alpha", 200, "Matches of Alpha Ünï 蜂", `<option value="alpha" selected>Alpha Ünï 蜂</option>`)
	get("/matches?players=3", 200, "Alpha Ünï 蜂", "<option value=\"3\" selected>")
	get("/matches?players=2", 200, "No matches")
	get("/matches/"+id(match), 200, "crashed", "Download the report", "/logs/alpha", "Alpha Ünï 蜂")
	get("/matches/999", 404)
	get("/matches/"+id(match)+"/report.json", 200, `{"id":"game"}`)
	get("/matches/"+id(match)+"/logs/alpha", 200, "log of alpha")
	get("/matches/"+id(match)+"/logs/..%2F..%2Fx", 404)
	get("/teams/alpha", 200, "<h1>Alpha Ünï 蜂</h1>", "<code>alpha</code>", "https://example.com/alpha", "v1 (01234567)", "Recent matches", "Rating", "1 / 20")
	get("/teams/nobody", 404)
	get("/builds/1/log", 200, "build output")
	get("/api/leaderboard", 200, `"team":"alpha"`, `"names":{`, `"alpha":"Alpha Ünï 蜂"`, `"perFormat"`)
	get("/api/matches?team=alpha", 200, `"gameId":"game"`)
	get("/api/matches/"+id(match), 200, `"name":"Alpha Ünï 蜂"`, `"place":1`, `"players":3`)
	get("/api/matches/999", 404)
	get("/api/matches?after="+id(match), 200, "[]")
	get("/api/teams", 200, `"name":"Alpha Ünï 蜂"`, `"id":"alpha"`)
	get("/static/style.css", 200, "body")
	get("/specs", 200, "Specifications", "Quota", "<h3>Map</h3>", "<code>forage</code>")
	get("/screen", 200, "/api/leaderboard")

	// Expired replays
	store.PruneFiles(1)
	newer, _ := store.RecordMatch(MatchInfo{}, fakeResult("m", []Bot{a, b, c}, []uint{5, 3, 0}, []BotStatus{Finished, Finished, Finished}))
	store.PruneFiles(1)
	get("/matches/"+id(match), 200, "expired")
	get("/matches/"+id(newer), 200, "Watch the replay")
	// A registered team that has not played yet
	store.SavePoolState(&PoolState{Teams: []TeamState{{Team: Team{Name: "Newcomer 🐝", ID: "newcomer"}}}})
	get("/", 200, "Teams not playing", `href="/teams/newcomer"`, "no version built yet")
	get("/teams/newcomer", 200, "<h1>Newcomer 🐝</h1>", "3 players", "Recent matches")
}

func TestUnregisteredTeamsAreNotInTheLadder(t *testing.T) {
	store := newTestStore(t)
	settings := testSettings(Format{"m", 3})

	a := Bot{Name: "alpha", Image: "img", Commit: "a"}
	b := Bot{Name: "beta", Image: "img", Commit: "b"}
	c := Bot{Name: "gamma", Image: "img", Commit: "c"}
	store.RecordMatch(MatchInfo{}, fakeResult("m", []Bot{a, b, c}, []uint{5, 3, 1}, []BotStatus{Finished, Finished, Finished}))

	// Gamma is not in the registry any more
	store.SavePoolState(&PoolState{UpdatedAt: time.Now(), Teams: []TeamState{
		{Team: Team{Name: "alpha", ID: "alpha"}, Bot: &a},
		{Team: Team{Name: "beta", ID: "beta"}, Bot: &b},
	}})

	view, err := store.Ladder(settings, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Rows) != 2 || len(view.History) != 2 || len(view.Teams) != 2 {
		t.Errorf("expected 2 registered teams in the ladder, got %d rows, %d histories, %d teams", len(view.Rows), len(view.History), len(view.Teams))
	}
	for _, table := range view.Tables {
		if len(table.Teams) != 2 {
			t.Errorf("expected 2 teams in the %s table, got %d", table.Format.Key(), len(table.Teams))
		}
	}
	if len(view.Unregistered) != 1 || view.Unregistered[0].Team != "gamma" || len(view.UnregisteredHistory) != 1 {
		t.Errorf("expected gamma alone as unregistered, got %+v", view.Unregistered)
	}
	// Its history is still there
	if view.Row("gamma") == nil || view.TeamHistory("gamma") == nil {
		t.Error("the row and history of an unregistered team should still be available")
	}

	web, err := NewWeb(&Config{Timezone: "Europe/Helsinki", Ladder: settings}, store)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(web.Handler())
	defer server.Close()
	get := func(path string) string {
		t.Helper()
		res, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: status %d", path, res.StatusCode)
		}
		return string(body)
	}

	home := get("/")
	if strings.Contains(home, `data-team="gamma"`) {
		t.Error("an unregistered team should not be a row of the ladder")
	}
	if strings.Contains(home, `"team":"gamma"`) {
		t.Error("an unregistered team should not be in the chart")
	}
	for _, s := range []string{`data-team="alpha"`, "Teams not playing", `href="/teams/gamma"`, "no longer registered"} {
		if !strings.Contains(home, s) {
			t.Errorf("expected %q on the front page", s)
		}
	}
	page := get("/teams/gamma")
	for _, s := range []string{"<h1>gamma</h1>", "no longer registered", "Rating", `id="rating-data"`} {
		if !strings.Contains(page, s) {
			t.Errorf("expected %q on the page of an unregistered team", s)
		}
	}
}
