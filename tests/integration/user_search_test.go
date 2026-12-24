//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/D1sordxr/arcane-chat-backend/internal/application/user/query"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/postgres"
)

func searchAllPages(t *testing.T, store *postgres.UserStore, text string, limit int) [][]domainUser.Summary {
	t.Helper()

	search := query.NewSearch(store)
	var (
		pages  [][]domainUser.Summary
		cursor domainUser.SearchCursor
	)
	for range 50 {
		out, err := search.Handle(t.Context(), query.SearchIn{Query: text, Limit: limit, Cursor: cursor})
		if err != nil {
			t.Fatalf("search %q page %d: %v", text, len(pages)+1, err)
		}

		pages = append(pages, out.Users)
		if !out.HasMore {
			return pages
		}
		cursor = out.NextCursor
	}

	t.Fatalf("search %q did not reach the last page", text)
	return nil
}

func usernames(users []domainUser.Summary) []string {
	names := make([]string, 0, len(users))
	for _, user := range users {
		names = append(names, user.Username)
	}

	return names
}

func TestPostgresUserSearchMatching(t *testing.T) {
	resetState(t)

	_, userStore, _, _, _ := newStores()
	mustSaveUser(t, userStore, "alice", "alice@example.com")
	mustSaveUser(t, userStore, "Malik", "boss@example.com")
	mustSaveUser(t, userStore, "bob_smith", "bob@example.com")
	mustSaveUser(t, userStore, "bobxsmith", "bobx@example.com")

	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{name: "part_of_username_any_case", query: "ALI", want: []string{"alice", "Malik"}},
		{name: "underscore_is_literal", query: "b_s", want: []string{"bob_smith"}},
		{name: "percent_is_literal", query: "b%s", want: nil},
		{name: "full_email", query: "boss@example.com", want: []string{"Malik"}},
		{name: "full_email_any_case", query: "Boss@Example.com", want: []string{"Malik"}},
		{name: "email_domain", query: "@example.com", want: nil},
		{name: "part_of_email", query: "boss@example", want: nil},
		{name: "email_local_part", query: "boss", want: nil},
		{name: "no_match", query: "zed", want: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pages := searchAllPages(t, userStore, tc.query, 10)
			if got := usernames(pages[0]); !slices.Equal(got, tc.want) {
				t.Errorf("search %q = %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}

func TestPostgresUserSearchPageBoundaries(t *testing.T) {
	resetState(t)

	_, userStore, _, _, _ := newStores()

	const stored = 6
	want := make([]uuid.UUID, 0, stored)
	for i := range stored {
		user := mustSaveUser(t, userStore, fmt.Sprintf("user%d", i), fmt.Sprintf("user%d@example.com", i))
		want = append(want, user.UserID)
	}
	mustSaveUser(t, userStore, "someone", "someone@example.com")

	cases := []struct {
		limit     int
		wantPages []int
	}{
		{limit: 1, wantPages: []int{1, 1, 1, 1, 1, 1}},
		{limit: 3, wantPages: []int{3, 3}},
		{limit: 4, wantPages: []int{4, 2}},
		{limit: 5, wantPages: []int{5, 1}},
		{limit: 6, wantPages: []int{6}},
		{limit: 7, wantPages: []int{6}},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("limit_%d", tc.limit), func(t *testing.T) {
			pages := searchAllPages(t, userStore, "user", tc.limit)

			var (
				sizes []int
				got   []uuid.UUID
			)
			for _, page := range pages {
				sizes = append(sizes, len(page))
				for _, user := range page {
					got = append(got, user.UserID)
				}
			}
			if !slices.Equal(sizes, tc.wantPages) {
				t.Errorf("page sizes = %v, want %v", sizes, tc.wantPages)
			}
			if !slices.Equal(got, want) {
				t.Errorf("users = %v, want %v", got, want)
			}
		})
	}
}

func TestPostgresUserSearchPagesThroughEqualUsernames(t *testing.T) {
	resetState(t)

	_, userStore, _, _, _ := newStores()

	want := make(map[uuid.UUID]struct{})
	for i, username := range []string{"alex", "Alex", "alex", "ALEX", "alex"} {
		user := mustSaveUser(t, userStore, username, fmt.Sprintf("alex%d@example.com", i))
		want[user.UserID] = struct{}{}
	}

	pages := searchAllPages(t, userStore, "alex", 2)
	if len(pages) != 3 {
		t.Errorf("pages = %d, want 3", len(pages))
	}

	seen := make(map[uuid.UUID]struct{})
	for _, page := range pages {
		for _, user := range page {
			if _, ok := seen[user.UserID]; ok {
				t.Errorf("user %s returned twice", user.UserID)
			}
			seen[user.UserID] = struct{}{}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("found %d users, want %d", len(seen), len(want))
	}
}

func TestPostgresUserSearchKeepsPositionWhenUsersRegister(t *testing.T) {
	resetState(t)

	_, userStore, _, _, _ := newStores()
	for _, name := range []string{"user_b", "user_d", "user_f"} {
		mustSaveUser(t, userStore, name, name+"@example.com")
	}

	search := query.NewSearch(userStore)
	first, err := search.Handle(t.Context(), query.SearchIn{Query: "user", Limit: 2})
	if err != nil {
		t.Fatalf("first page: %v", err)
	}

	mustSaveUser(t, userStore, "user_a", "user_a@example.com")
	mustSaveUser(t, userStore, "user_e", "user_e@example.com")

	second, err := search.Handle(t.Context(), query.SearchIn{Query: "user", Limit: 2, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("second page: %v", err)
	}

	if got, want := usernames(first.Users), []string{"user_b", "user_d"}; !slices.Equal(got, want) {
		t.Errorf("first page = %v, want %v", got, want)
	}
	if got, want := usernames(second.Users), []string{"user_e", "user_f"}; !slices.Equal(got, want) {
		t.Errorf("second page = %v, want %v", got, want)
	}
	if second.HasMore {
		t.Error("second page reports more users")
	}
}

func TestE2EUserSearchOverHTTP(t *testing.T) {
	resetState(t)
	stack := startE2EStack(t)

	_, cookie := registerAndLogin(t, stack.gw, "searcher", "searcher@example.com", "search-password")
	aliceID, _ := registerAndLogin(t, stack.gw, "alice_one", "alice.one@example.com", "search-password")
	registerAndLogin(t, stack.gw, "alice_two", "alice.two@example.com", "search-password")
	registerAndLogin(t, stack.gw, "alice_three", "alice.three@example.com", "search-password")

	type page struct {
		Users      []map[string]any `json:"users"`
		NextCursor *string          `json:"next_cursor"`
	}

	get := func(params url.Values) page {
		t.Helper()

		resp := doAPIJSON(t, stack.gw, http.MethodGet, "/v1/users?"+params.Encode(), cookie, nil)
		if resp.status != http.StatusOK {
			t.Fatalf("search %v: status=%d body=%s", params, resp.status, resp.body)
		}
		if strings.Contains(string(resp.body), "example.com") || strings.Contains(string(resp.body), "email") {
			t.Errorf("search %v leaks email: %s", params, resp.body)
		}

		var out page
		if err := json.Unmarshal(resp.body, &out); err != nil {
			t.Fatalf("unmarshal search: %v", err)
		}
		if out.NextCursor == nil {
			t.Fatalf("search %v has no next_cursor field: %s", params, resp.body)
		}

		return out
	}

	first := get(url.Values{"query": {"alice"}, "limit": {"2"}})
	if len(first.Users) != 2 || *first.NextCursor == "" {
		t.Fatalf("first page = %+v, want 2 users and a cursor", first)
	}
	second := get(url.Values{"query": {"alice"}, "limit": {"2"}, "cursor": {*first.NextCursor}})
	if len(second.Users) != 1 || *second.NextCursor != "" {
		t.Fatalf("second page = %+v, want 1 user and no cursor", second)
	}

	byEmail := get(url.Values{"query": {"alice.one@example.com"}})
	if len(byEmail.Users) != 1 || byEmail.Users[0]["user_id"] != aliceID {
		t.Errorf("email search = %+v, want %s", byEmail.Users, aliceID)
	}

	for _, params := range []url.Values{{}, {"query": {"a"}}, {"query": {"alice"}, "cursor": {"broken"}}} {
		resp := doAPIJSON(t, stack.gw, http.MethodGet, "/v1/users?"+params.Encode(), cookie, nil)
		if resp.status != http.StatusBadRequest {
			t.Errorf("search %v: status=%d, want 400, body=%s", params, resp.status, resp.body)
		}
	}

	anonymous := doAPIJSON(t, stack.gw, http.MethodGet, "/v1/users?query=alice", nil, nil)
	if anonymous.status != http.StatusUnauthorized {
		t.Errorf("anonymous search: status=%d, want 401", anonymous.status)
	}
}

func TestE2EChatListReturnsAllChats(t *testing.T) {
	resetState(t)
	stack := startE2EStack(t)

	_, cookie := registerAndLogin(t, stack.gw, "owner", "owner@example.com", "search-password")
	memberID, _ := registerAndLogin(t, stack.gw, "member", "member@example.com", "search-password")

	const chats = 101
	for i := range chats {
		resp := doAPIJSON(t, stack.gw, http.MethodPost, "/v1/chats", cookie, map[string]any{
			"name":       fmt.Sprintf("chat %d", i),
			"member_ids": []string{memberID},
		})
		if resp.status != http.StatusOK {
			t.Fatalf("create chat %d: status=%d body=%s", i, resp.status, resp.body)
		}
	}

	resp := doAPIJSON(t, stack.gw, http.MethodGet, "/v1/chats", cookie, nil)
	if resp.status != http.StatusOK {
		t.Fatalf("list chats: status=%d body=%s", resp.status, resp.body)
	}

	var out map[string][]json.RawMessage
	if err := json.Unmarshal(resp.body, &out); err != nil {
		t.Fatalf("unmarshal chats: %v", err)
	}
	if len(out["chats"]) != chats {
		t.Errorf("chats = %d, want %d", len(out["chats"]), chats)
	}
	if _, ok := out["page"]; ok {
		t.Error("chat list still has page")
	}
}
