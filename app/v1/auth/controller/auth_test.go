package controller

import (
	"reflect"
	"testing"
)

type fakeSessionStore struct {
	sessions map[string][]loginSession
	deleted  []loginSession
}

func (f *fakeSessionStore) byChannel(channel string) []loginSession {
	return append([]loginSession{}, f.sessions[channel]...)
}

func (f *fakeSessionStore) delete(uid int64, token string) bool {
	f.deleted = append(f.deleted, loginSession{uid: uid, token: token})
	return true
}

func TestNormalizeLoginChannel(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", LoginChannelWeb},
		{"web", LoginChannelWeb},
		{"PC", LoginChannelWeb},
		{"desktop", LoginChannelWeb},
		{"mobile", LoginChannelMobile},
		{" MOBILE ", LoginChannelMobile},
		{"ios", LoginChannelMobile},
		{"android", LoginChannelMobile},
		{"flutter", LoginChannelMobile},
		{"app", LoginChannelMobile},
	}
	for _, c := range cases {
		if got := normalizeLoginChannel(c.raw); got != c.want {
			t.Errorf("normalizeLoginChannel(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

func TestRevokeChannelAdminSessionsIndependent(t *testing.T) {
	store := &fakeSessionStore{
		sessions: map[string][]loginSession{
			LoginChannelWeb: {
				{uid: 1, token: "web-admin-1"},
				{uid: 2, token: "web-admin-2"},
				{uid: 3, token: "web-member-3"},
			},
			LoginChannelMobile: {
				{uid: 1, token: "mobile-admin-1"},
				{uid: 2, token: "mobile-admin-2"},
				{uid: 3, token: "mobile-member-3"},
			},
		},
	}
	admins := map[int64]bool{1: true, 2: true}
	isAdmin := func(uid int64) bool { return admins[uid] }

	revoked := revokeChannelAdminSessions(store, LoginChannelMobile, isAdmin)
	want := []loginSession{
		{uid: 1, token: "mobile-admin-1"},
		{uid: 2, token: "mobile-admin-2"},
	}
	if !reflect.DeepEqual(revoked, want) {
		t.Fatalf("revoked = %+v, want %+v", revoked, want)
	}
	if len(store.sessions[LoginChannelWeb]) != 3 {
		t.Fatalf("PC 渠道会话被误清理: %+v", store.sessions[LoginChannelWeb])
	}
	if got := store.sessions[LoginChannelMobile][2]; got.token != "mobile-member-3" {
		t.Fatalf("普通用户会话被误清理: %+v", got)
	}
}

func TestRevokeChannelAdminSessionsSameUIDMultipleTokens(t *testing.T) {
	store := &fakeSessionStore{
		sessions: map[string][]loginSession{
			LoginChannelWeb: {
				{uid: 7, token: "web-a"},
				{uid: 7, token: "web-b"},
			},
		},
	}
	revoked := revokeChannelAdminSessions(store, LoginChannelWeb, func(uid int64) bool { return uid == 7 })
	if len(revoked) != 2 {
		t.Fatalf("同一管理员在同渠道的旧令牌应全部清理，得到 %+v", revoked)
	}
}
