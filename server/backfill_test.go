package main

import (
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// backfillTestPlugin returns a plugin whose channel ch1 holds history (newest
// first, as GetPostsForChannel returns it), paged two posts at a time.
func backfillTestPlugin(t *testing.T, history []*model.Post, existing map[string]*model.Post) (*Plugin, map[string][]byte) {
	t.Helper()
	p, api, store := newTestPlugin(t, nil)
	p.setConfiguration(&configuration{ShameReposts: true})
	p.botUserID = "bot"

	api.On("GetConfig").Return(&model.Config{})
	api.On("GetPostsForChannel", "ch1", mock.AnythingOfType("int"), backfillPageSize).Return(
		func(_ string, page, _ int) *model.PostList {
			list := model.NewPostList()
			for i := page * 2; i < len(history) && i < page*2+2; i++ {
				list.AddPost(history[i])
				list.AddOrder(history[i].Id)
			}
			return list
		},
		func(string, int, int) *model.AppError { return nil })
	api.On("GetPost", mock.AnythingOfType("string")).Return(
		func(id string) *model.Post { return existing[id] },
		func(id string) *model.AppError {
			if existing[id] == nil {
				return model.NewAppError("GetPost", "not_found", nil, "", 404)
			}
			return nil
		})

	origDelay, origResolve := backfillShortLinkDelay, resolveShortLink
	backfillShortLinkDelay = 0
	resolveShortLink = func(raw string) string {
		if raw == "https://bit.ly/abc" {
			return "https://example.com/story?utm_source=bitly"
		}
		return raw
	}
	t.Cleanup(func() { backfillShortLinkDelay, resolveShortLink = origDelay, origResolve })
	return p, store
}

func TestBackfillChannel(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mk := func(id, user, msg string, days int) *model.Post {
		return &model.Post{Id: id, UserId: user, ChannelId: "ch1", Message: msg, CreateAt: t0.AddDate(0, 0, days).UnixMilli()}
	}
	history := []*model.Post{ // newest first
		mk("p5", "carol", "https://example.com/story", 40),
		mk("p4", "bot", "SHAME https://example.com/other", 30),
		mk("p3", "bob", "https://bit.ly/abc and https://youtu.be/dQw4w9WgXcQ", 20),
		mk("p2", "alice", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", 10),
		{Id: "p1", UserId: "dave", ChannelId: "ch1", Message: "https://example.com/story", CreateAt: t0.UnixMilli(), DeleteAt: 1},
	}

	p, _ := backfillTestPlugin(t, history, nil)
	res, err := p.backfillChannel("ch1")
	require.NoError(t, err)
	assert.Equal(t, 3, res.posts, "deleted and bot posts are skipped")
	assert.Equal(t, 2, res.links)

	// Earliest live post wins; bit.ly resolves to the same story as p5.
	story, ok := p.loadSeenLink(repostKey("ch1", "example.com/story"))
	require.True(t, ok)
	assert.Equal(t, "p3", story.PostID)
	assert.Equal(t, "bob", story.UserID)

	video, ok := p.loadSeenLink(repostKey("ch1", "youtube.com/watch?v=dQw4w9WgXcQ"))
	require.True(t, ok)
	assert.Equal(t, "p2", video.PostID)

	_, ok = p.loadSeenLink(repostKey("ch1", "example.com/other"))
	assert.False(t, ok, "the bot's own posts are not recorded")
}

func TestBackfillChannel_KeepsEarlierExistingRecord(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	history := []*model.Post{
		{Id: "p2", UserId: "bob", ChannelId: "ch1", Message: "https://example.com/a", CreateAt: t0.AddDate(0, 0, 5).UnixMilli()},
	}
	p, _ := backfillTestPlugin(t, history, map[string]*model.Post{"p1": {Id: "p1"}})
	key := repostKey("ch1", "example.com/a")
	p.saveSeenLink(key, seenLink{PostID: "p1", UserID: "alice", CreateAt: t0.UnixMilli()})

	res, err := p.backfillChannel("ch1")
	require.NoError(t, err)
	assert.Equal(t, 0, res.links)
	got, _ := p.loadSeenLink(key)
	assert.Equal(t, "p1", got.PostID)
}

func TestExecuteCommand_Backfill(t *testing.T) {
	t.Run("non-admin is refused", func(t *testing.T) {
		p, api, _ := newTestPlugin(t, nil)
		p.setConfiguration(&configuration{ShameReposts: true})
		api.On("HasPermissionTo", "u1", model.PermissionManageSystem).Return(false)

		resp, _ := p.ExecuteCommand(nil, &model.CommandArgs{Command: "/social-previews backfill", UserId: "u1", ChannelId: "ch1"})
		assert.Contains(t, resp.Text, "Only system admins")
	})

	t.Run("feature disabled", func(t *testing.T) {
		p, api, _ := newTestPlugin(t, nil)
		api.On("HasPermissionTo", "u1", model.PermissionManageSystem).Return(true)

		resp, _ := p.ExecuteCommand(nil, &model.CommandArgs{Command: "/social-previews backfill", UserId: "u1", ChannelId: "ch1"})
		assert.Contains(t, resp.Text, "turned off")
	})

	t.Run("admin runs backfill and gets a report", func(t *testing.T) {
		history := []*model.Post{{Id: "p1", UserId: "alice", ChannelId: "ch1", Message: "https://example.com/a", CreateAt: 1}}
		p, _ := backfillTestPlugin(t, history, nil)
		api := p.API.(interface {
			On(string, ...interface{}) *mock.Call
		})
		api.On("HasPermissionTo", "u1", model.PermissionManageSystem).Return(true)
		done := make(chan string, 1)
		api.On("SendEphemeralPost", "u1", mock.AnythingOfType("*model.Post")).Run(func(args mock.Arguments) {
			done <- args.Get(1).(*model.Post).Message
		}).Return(&model.Post{})

		resp, _ := p.ExecuteCommand(nil, &model.CommandArgs{Command: "/social-previews backfill", UserId: "u1", ChannelId: "ch1"})
		assert.Contains(t, resp.Text, "Started backfilling")

		select {
		case msg := <-done:
			assert.Contains(t, msg, "scanned 1 posts and recorded 1 links")
		case <-time.After(5 * time.Second):
			t.Fatal("backfill did not report")
		}
	})
}
