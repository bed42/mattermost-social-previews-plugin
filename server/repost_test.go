package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCanonicalRepostLink(t *testing.T) {
	groups := [][]string{
		{
			"https://www.reddit.com/r/golang/comments/abc123/title/",
			"http://old.reddit.com/r/golang/comments/abc123/other_slug",
			"https://WWW.Reddit.com/r/golang/comments/abc123/title?utm_source=share&utm_medium=web#comments",
			"https://redd.it/abc123",
		},
		{
			"https://www.youtube.com/watch?v=dQw4w9WgXcQ&si=xyz",
			"https://m.youtube.com/watch?feature=share&v=dQw4w9WgXcQ",
			"https://youtu.be/dQw4w9WgXcQ?si=abc",
			"https://youtube.com/shorts/dQw4w9WgXcQ",
		},
		{
			"https://twitter.com/someone/status/123",
			"https://x.com/SomeOne/status/123?s=20&t=abc",
			"https://mobile.twitter.com/someone/status/123",
			"https://fxtwitter.com/someone/status/123",
		},
		{
			"https://www.instagram.com/p/Cabc123/",
			"https://instagram.com/reel/Cabc123/?igsh=xyz",
		},
		{
			"https://www.tiktok.com/@australiangreens/photo/7712206707547507989?_r=1",
			"https://www.tiktok.com/@australiangreens/video/7712206707547507989",
		},
		{
			"https://example.com/article?b=2&a=1",
			"http://www.example.com/article/?a=1&b=2&utm_campaign=x#top",
		},
	}
	for _, g := range groups {
		want := canonicalRepostLink(g[0])
		for _, u := range g[1:] {
			assert.Equal(t, want, canonicalRepostLink(u), u)
		}
	}

	assert.NotEqual(t, canonicalRepostLink("https://example.com/a?id=1"), canonicalRepostLink("https://example.com/a?id=2"))
	assert.NotEqual(t, canonicalRepostLink("https://youtu.be/aaaaaaaa"), canonicalRepostLink("https://youtu.be/bbbbbbbb"))
	assert.NotEqual(t, canonicalRepostLink("https://example.com/Page"), canonicalRepostLink("https://example.com/page"))
	// A comment permalink is not the same as its post.
	assert.NotEqual(t,
		canonicalRepostLink("https://reddit.com/r/x/comments/abc/slug/c1"),
		canonicalRepostLink("https://reddit.com/r/x/comments/abc/slug"))
}

func TestResolveShortLink(t *testing.T) {
	var hits []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path)
		switch r.URL.Path {
		case "/hop1":
			http.Redirect(w, r, "/hop2", http.StatusMovedPermanently)
		case "/hop2":
			http.Redirect(w, r, "https://www.tiktok.com/@u/photo/42?_r=1", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	host := strings.TrimPrefix(server.URL, "http://")
	shortLinkHosts["127.0.0.1"] = true
	defer delete(shortLinkHosts, "127.0.0.1")

	got := resolveShortLink("http://" + host + "/hop1")
	assert.Equal(t, "https://www.tiktok.com/@u/photo/42?_r=1", got)
	assert.Equal(t, []string{"/hop1", "/hop2"}, hits, "destination must not be fetched")
	assert.Equal(t, "tiktok.com/video/42", canonicalRepostLink("http://"+host+"/hop1"))

	// Non-short links are returned untouched without a request.
	hits = nil
	assert.Equal(t, "https://example.com/x", resolveShortLink("https://example.com/x"))
	assert.Empty(t, hits)

	assert.True(t, isShortLink(mustParseURL(t, "https://www.reddit.com/r/pics/s/AbC123")))
	assert.True(t, isShortLink(mustParseURL(t, "https://www.tiktok.com/t/ZTabc/")))
	assert.False(t, isShortLink(mustParseURL(t, "https://www.reddit.com/r/pics/comments/abc")))
}

func TestIsGIFLink(t *testing.T) {
	assert.True(t, isGIFLink("https://bed.wtf/g/QBXk.gif"))
	assert.True(t, isGIFLink("https://example.com/a/B.GIF?width=100#x"))
	assert.True(t, isGIFLink("example.com/a/b.gif?w=1")) // canonical form
	assert.False(t, isGIFLink("https://example.com/gif"))
	assert.False(t, isGIFLink("https://example.com/page?file=a.gif"))
	assert.False(t, isGIFLink("https://example.com/a.gifv"))

	// GIF sites, including subdomains and canonical forms.
	for _, u := range []string{
		"https://giphy.com/gifs/cat-funny-abc123",
		"https://media.giphy.com/media/abc123/giphy.webp",
		"https://gph.is/g/abc",
		"https://tenor.com/view/cat-gif-123",
		"https://media.tenor.com/abc/cat.mp4",
		"tenor.com/view/cat-gif-123",
	} {
		assert.True(t, isGIFLink(u), u)
	}
	assert.False(t, isGIFLink("https://notgiphy.com/x"))
	assert.False(t, isGIFLink("https://example.com/giphy.com"))
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}

func TestHumanizeAgo(t *testing.T) {
	day := 24 * time.Hour
	cases := map[time.Duration]string{
		30 * time.Second: "just now",
		time.Minute:      "1 minute ago",
		5 * time.Minute:  "5 minutes ago",
		3 * time.Hour:    "3 hours ago",
		day:              "1 day ago",
		6 * day:          "6 days ago",
		7 * day:          "1 week ago",
		20 * day:         "2 weeks ago",
		60 * day:         "2 months ago",
		400 * day:        "1 year ago",
	}
	for d, want := range cases {
		assert.Equal(t, want, humanizeAgo(d), d.String())
	}
}

func TestCheckReposts(t *testing.T) {
	const link = "https://bsky.app/profile/someone.bsky.social/post/3abc"
	setup := func(t *testing.T, enabled bool) (*Plugin, *[]*model.Post, map[string]*model.Post) {
		p, api, _ := newTestPlugin(t, nil)
		p.setConfiguration(&configuration{ShameReposts: enabled})
		p.botUserID = "bot"

		posts := map[string]*model.Post{}
		api.On("GetPost", mock.AnythingOfType("string")).Return(
			func(id string) *model.Post { return posts[id] },
			func(id string) *model.AppError {
				if posts[id] == nil {
					return model.NewAppError("GetPost", "not_found", nil, "", 404)
				}
				return nil
			})
		api.On("GetUser", "alice").Return(&model.User{Id: "alice", Username: "alice"}, nil)
		siteURL := "https://chat.example.com/"
		api.On("GetConfig").Return(&model.Config{ServiceSettings: model.ServiceSettings{SiteURL: &siteURL}})
		api.On("GetChannel", "ch1").Return(&model.Channel{Id: "ch1", TeamId: "team1"}, nil)
		api.On("GetTeam", "team1").Return(&model.Team{Id: "team1", Name: "myteam"}, nil)

		var created []*model.Post
		api.On("CreatePost", mock.AnythingOfType("*model.Post")).Return(
			func(post *model.Post) *model.Post { created = append(created, post); return post },
			func(*model.Post) *model.AppError { return nil })
		return p, &created, posts
	}

	post := func(id, user, channel, msg string, at time.Time) *model.Post {
		return &model.Post{Id: id, UserId: user, ChannelId: channel, Message: msg, CreateAt: at.UnixMilli()}
	}
	t0 := time.Now()

	t.Run("repost in same channel is shamed", func(t *testing.T) {
		p, created, posts := setup(t, true)
		first := post("p1", "alice", "ch1", "look "+link, t0)
		posts["p1"] = first
		p.checkReposts(first)
		require.Empty(t, *created)

		p.checkReposts(post("p2", "bob", "ch1", "lol "+link+"?utm_source=share", t0.Add(15*24*time.Hour)))
		require.Len(t, *created, 1)
		got := (*created)[0]
		assert.Equal(t, "bot", got.UserId)
		assert.Equal(t, "ch1", got.ChannelId)
		assert.Equal(t, "SHAME, this link was posted by @alice [2 weeks ago](https://chat.example.com/myteam/pl/p1)\n"+shameGIF, got.Message)

		// The original stays the reference.
		p.checkReposts(post("p3", "carol", "ch1", link, t0.Add(16*24*time.Hour)))
		require.Len(t, *created, 2)
		assert.Contains(t, (*created)[1].Message, "@alice")
	})

	t.Run("reposting your own link is not shamed", func(t *testing.T) {
		p, created, posts := setup(t, true)
		posts["p1"] = post("p1", "alice", "ch1", link, t0)
		p.checkReposts(posts["p1"])
		p.checkReposts(post("p2", "alice", "ch1", link, t0.Add(time.Hour)))
		assert.Empty(t, *created)

		// Someone else reposting it is still shamed, naming the original poster.
		p.checkReposts(post("p3", "bob", "ch1", link, t0.Add(2*time.Hour)))
		require.Len(t, *created, 1)
		assert.Contains(t, (*created)[0].Message, "@alice [2 hours ago]")
	})

	t.Run("other channel is not a repost", func(t *testing.T) {
		p, created, posts := setup(t, true)
		posts["p1"] = post("p1", "alice", "ch1", link, t0)
		p.checkReposts(posts["p1"])
		p.checkReposts(post("p2", "bob", "ch2", link, t0.Add(time.Hour)))
		assert.Empty(t, *created)
	})

	t.Run("deleted original is replaced", func(t *testing.T) {
		p, created, posts := setup(t, true)
		posts["p1"] = post("p1", "alice", "ch1", link, t0)
		p.checkReposts(posts["p1"])
		posts["p1"].DeleteAt = t0.UnixMilli()

		p.checkReposts(post("p2", "bob", "ch1", link, t0.Add(time.Hour)))
		assert.Empty(t, *created)
	})

	t.Run("disabled", func(t *testing.T) {
		p, created, posts := setup(t, false)
		posts["p1"] = post("p1", "alice", "ch1", link, t0)
		p.checkReposts(posts["p1"])
		p.checkReposts(post("p2", "bob", "ch1", link, t0.Add(time.Hour)))
		assert.Empty(t, *created)
	})

	t.Run("ordinary website links count", func(t *testing.T) {
		p, created, posts := setup(t, true)
		posts["p1"] = post("p1", "alice", "ch1", "read https://example.com/article?utm_source=x", t0)
		p.checkReposts(posts["p1"])
		p.checkReposts(post("p2", "bob", "ch1", "https://www.example.com/article/", t0.Add(3*24*time.Hour)))
		require.Len(t, *created, 1)
		assert.Contains(t, (*created)[0].Message, "@alice [3 days ago]")
	})

	t.Run("gif links are ignored", func(t *testing.T) {
		p, created, posts := setup(t, true)
		msg := "https://bed.wtf/g/QBXk.gif https://media.example.com/funny.GIF?w=200"
		posts["p1"] = post("p1", "alice", "ch1", msg, t0)
		p.checkReposts(posts["p1"])
		p.checkReposts(post("p2", "bob", "ch1", msg, t0.Add(time.Hour)))
		assert.Empty(t, *created)
	})

	t.Run("links in code and Mattermost permalinks are ignored", func(t *testing.T) {
		p, created, posts := setup(t, true)
		posts["p1"] = post("p1", "alice", "ch1", "https://chat.example.com/myteam/pl/abc `https://example.com/code`", t0)
		p.checkReposts(posts["p1"])
		p.checkReposts(post("p2", "bob", "ch1", "https://chat.example.com/myteam/pl/abc `https://example.com/code`", t0.Add(time.Hour)))
		assert.Empty(t, *created)
	})
}
