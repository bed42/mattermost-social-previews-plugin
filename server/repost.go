package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// shameGIF is appended to the repost notice.
const shameGIF = "https://bed.wtf/g/QBXk.gif"

// repostKeyPrefix prefixes KV keys recording where a link was first posted.
const repostKeyPrefix = "seen_"

// seenLink records the first post of a link in a channel.
type seenLink struct {
	PostID   string `json:"post_id"`
	UserID   string `json:"user_id"`
	CreateAt int64  `json:"create_at"`
}

// extractRepostLinks returns every link in a message outside code formatting,
// except links to this Mattermost server itself.
func extractRepostLinks(message, siteURL string) []string {
	return extractGenericURLs(stripBacktickContent(message), nil, siteURL)
}

// shortLinkHosts are link shorteners and share-link hosts whose links only
// redirect elsewhere. They are resolved over HTTP so they match the full link.
// Shorteners that encode the target in the URL itself (youtu.be, redd.it) are
// handled in canonicalizePlatformLink without a request. Override in tests.
var shortLinkHosts = map[string]bool{
	"vt.tiktok.com": true, "vm.tiktok.com": true,
	"t.co": true, "bit.ly": true, "tinyurl.com": true, "ow.ly": true, "buff.ly": true,
	"is.gd": true, "goo.gl": true, "t.ly": true, "rb.gy": true, "cutt.ly": true,
	"shorturl.at": true, "lnkd.in": true, "dlvr.it": true, "trib.al": true,
	"amzn.to": true, "amzn.eu": true, "a.co": true, "spoti.fi": true, "apple.co": true,
	"fb.me": true, "on.fb.me": true, "pin.it": true, "share.google": true, "flip.it": true,
	"tinyurl.is": true, "s.id": true,
}

// isShortLink reports whether u only redirects to the real link. Besides the
// shortener hosts, this covers path-based share links such as Reddit's
// /r/sub/s/xyz and TikTok's /t/xyz.
func isShortLink(u *url.URL) bool {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if shortLinkHosts[host] {
		return true
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case strings.HasSuffix(host, "reddit.com") && len(parts) == 4 && parts[0] == "r" && parts[2] == "s":
		return true
	case strings.HasSuffix(host, "tiktok.com") && len(parts) == 2 && parts[0] == "t":
		return true
	case (host == "facebook.com" || host == "m.facebook.com") && len(parts) >= 2 && parts[0] == "share":
		return true
	}
	return false
}

// resolveShortLink follows a short link's redirects until it leaves the
// shorteners, without fetching the destination page. Returns rawURL unchanged
// if it isn't a short link or can't be resolved.
var resolveShortLink = func(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || !isShortLink(u) {
		return rawURL
	}
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return http.ErrUseLastResponse
			}
			if !isShortLink(req.URL) {
				return http.ErrUseLastResponse // stop before fetching the destination
			}
			return nil
		},
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return rawURL
	}
	// Some shorteners (e.g. t.co) only send an HTTP redirect to non-browser clients.
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MattermostSocialPreviews/1.0)")
	resp, err := client.Do(req)
	if err != nil {
		return rawURL
	}
	resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if loc, err := resp.Request.URL.Parse(resp.Header.Get("Location")); err == nil && loc.Host != "" {
			return loc.String()
		}
		return rawURL
	}
	return resp.Request.URL.String()
}

// canonicalRepostLink resolves short links and reduces a URL to a canonical
// host + path + non-tracking query, so different forms of the same link
// compare equal: scheme, "www."/"m." prefixes, host case, trailing slash,
// fragment and query order are ignored, and links to the same YouTube video,
// Reddit post, tweet, Instagram post or TikTok are unified.
func canonicalRepostLink(rawURL string) string {
	return canonicalRepostLinkWith(rawURL, resolveShortLink)
}

// canonicalRepostLinkWith is canonicalRepostLink with a custom short-link resolver.
func canonicalRepostLinkWith(rawURL string, resolve func(string) string) string {
	u, err := url.Parse(resolve(rawURL))
	if err != nil || u.Host == "" {
		return rawURL
	}
	host := strings.ToLower(u.Hostname())
	for _, prefix := range []string{"www.", "m.", "mobile."} {
		host = strings.TrimPrefix(host, prefix)
	}
	path := strings.TrimRight(u.EscapedPath(), "/")

	q := u.Query()
	for key := range q {
		if trackingParams[strings.ToLower(key)] {
			q.Del(key)
		}
	}

	if canon, ok := canonicalizePlatformLink(host, path, q); ok {
		return canon
	}

	// Encode sorts by key; sort values too so ?a=2&a=1 matches ?a=1&a=2.
	for _, v := range q {
		sort.Strings(v)
	}
	norm := host + path
	if enc := q.Encode(); enc != "" {
		norm += "?" + enc
	}
	return norm
}

// canonicalizePlatformLink maps the different URL forms of a post on a known
// platform to one canonical form. host is lowercased without www./m. prefix.
func canonicalizePlatformLink(host, path string, q url.Values) (string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	at := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}

	switch host {
	case "youtube.com", "music.youtube.com":
		if at(0) == "watch" && q.Get("v") != "" {
			return "youtube.com/watch?v=" + q.Get("v"), true
		}
		if (at(0) == "shorts" || at(0) == "live" || at(0) == "embed") && at(1) != "" {
			return "youtube.com/watch?v=" + at(1), true
		}
	case "youtu.be":
		if at(0) != "" {
			return "youtube.com/watch?v=" + at(0), true
		}
	case "reddit.com", "old.reddit.com", "new.reddit.com", "np.reddit.com":
		// /r/sub/comments/id[/slug[/commentid]] or /comments/id[/slug[/commentid]]
		i := 0
		if at(0) == "r" {
			i = 2
		}
		if at(i) == "comments" && at(i+1) != "" {
			canon := "reddit.com/comments/" + at(i+1)
			if c := at(i + 3); c != "" {
				canon += "/" + c
			}
			return canon, true
		}
	case "redd.it":
		if at(0) != "" {
			return "reddit.com/comments/" + at(0), true
		}
	case "twitter.com", "x.com", "fxtwitter.com", "vxtwitter.com", "fixupx.com", "fixvx.com":
		if at(1) == "status" && at(2) != "" {
			return "x.com/status/" + at(2), true
		}
	case "instagram.com":
		if (at(0) == "p" || at(0) == "reel" || at(0) == "reels" || at(0) == "tv") && at(1) != "" {
			return "instagram.com/p/" + at(1), true
		}
	case "tiktok.com":
		if strings.HasPrefix(at(0), "@") && (at(1) == "video" || at(1) == "photo") && at(2) != "" {
			return "tiktok.com/video/" + at(2), true
		}
	}
	return "", false
}

// gifHosts are GIF sites (and their subdomains, e.g. media.giphy.com) whose
// links are always reaction GIFs.
var gifHosts = []string{"giphy.com", "gph.is", "tenor.com", "tenor.co"}

// isGIFLink reports whether a URL (raw, or canonical "host/path?query") is a
// .gif file or on a GIF site. GIFs are reaction images that get reused all
// the time, so reposting one is not shameful.
func isGIFLink(link string) bool {
	var host, path string
	if u, err := url.Parse(link); err == nil && u.Host != "" {
		host, path = u.Hostname(), u.Path
	} else {
		path = link
		if i := strings.IndexAny(path, "?#"); i >= 0 {
			path = path[:i]
		}
		if i := strings.Index(path, "/"); i >= 0 {
			host = path[:i]
		} else {
			host = path
		}
	}
	host = strings.ToLower(host)
	for _, h := range gifHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return strings.HasSuffix(strings.ToLower(strings.TrimRight(path, "/")), ".gif")
}

// canonicalLinks returns the distinct canonical links in a message, leaving
// out .gif links.
func canonicalLinks(message, siteURL string, resolve func(string) string) []string {
	seen := map[string]bool{}
	var out []string
	for _, link := range extractRepostLinks(message, siteURL) {
		if isGIFLink(link) {
			continue
		}
		norm := canonicalRepostLinkWith(link, resolve)
		if isGIFLink(norm) { // a short link that resolved to a .gif
			continue
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}

// siteURL returns the Mattermost server's configured Site URL, or "".
func (p *Plugin) siteURL() string {
	if cfg := p.API.GetConfig(); cfg != nil && cfg.ServiceSettings.SiteURL != nil {
		return *cfg.ServiceSettings.SiteURL
	}
	return ""
}

// repostKey builds the KV key for a link in a channel. Hashed to stay within
// the KV key length limit.
func repostKey(channelID, normalizedURL string) string {
	sum := sha256.Sum256([]byte(channelID + "|" + normalizedURL))
	return repostKeyPrefix + hex.EncodeToString(sum[:16])
}

// humanizeAgo renders a duration as "5 minutes ago", "3 days ago", "2 weeks ago" etc.
func humanizeAgo(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return fmt.Sprintf("1 %s ago", unit)
		}
		return fmt.Sprintf("%d %ss ago", n, unit)
	}
	const day = 24 * time.Hour
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute")
	case d < day:
		return plural(int(d/time.Hour), "hour")
	case d < 7*day:
		return plural(int(d/day), "day")
	case d < 30*day:
		return plural(int(d/(7*day)), "week")
	case d < 365*day:
		return plural(int(d/(30*day)), "month")
	default:
		return plural(int(d/(365*day)), "year")
	}
}

// checkReposts records the links in a new post and, for any already
// posted in the same channel, posts a follow-up shaming the reposter. The
// first post of a link stays the reference until it is deleted.
func (p *Plugin) checkReposts(post *model.Post) {
	cfg := p.getConfiguration()
	if !cfg.ShameReposts || p.botUserID == "" || post.UserId == p.botUserID || post.IsSystemMessage() {
		return
	}
	if p.isChannelExcluded(post.ChannelId) {
		return
	}

	var repeats []seenLink
	for _, norm := range canonicalLinks(post.Message, p.siteURL(), resolveShortLink) {
		key := repostKey(post.ChannelId, norm)

		if prev, ok := p.loadSeenLink(key); ok && prev.PostID != post.Id && p.postExists(prev.PostID) {
			// Reposting your own link isn't shameful; the original stays the reference.
			if prev.UserID != post.UserId {
				repeats = append(repeats, prev)
			}
			continue
		}
		// New link, or the original was deleted: this post becomes the reference.
		p.saveSeenLink(key, seenLink{PostID: post.Id, UserID: post.UserId, CreateAt: post.CreateAt})
	}

	if len(repeats) == 0 {
		return
	}

	lines := make([]string, 0, len(repeats))
	for _, prev := range repeats {
		lines = append(lines, fmt.Sprintf("SHAME, this link was posted by %s %s",
			p.posterName(prev.UserID), p.agoLink(prev, post)))
	}
	reply := &model.Post{
		UserId:    p.botUserID,
		ChannelId: post.ChannelId,
		RootId:    post.RootId,
		Message:   strings.Join(lines, "\n") + "\n" + shameGIF,
	}
	if _, appErr := p.API.CreatePost(reply); appErr != nil {
		p.API.LogWarn("SOCIAL PREVIEWS: Failed to post repost notice", "error", appErr.Error())
	}
}

func (p *Plugin) saveSeenLink(key string, link seenLink) {
	data, _ := json.Marshal(link)
	if appErr := p.API.KVSet(key, data); appErr != nil {
		p.API.LogWarn("SOCIAL PREVIEWS: Failed to record link", "error", appErr.Error())
	}
}

// postExists reports whether a post exists and hasn't been deleted.
func (p *Plugin) postExists(postID string) bool {
	post, appErr := p.API.GetPost(postID)
	return appErr == nil && post != nil && post.DeleteAt == 0
}

func (p *Plugin) loadSeenLink(key string) (seenLink, bool) {
	var prev seenLink
	data, appErr := p.API.KVGet(key)
	if appErr != nil || data == nil || json.Unmarshal(data, &prev) != nil || prev.PostID == "" {
		return prev, false
	}
	return prev, true
}

// posterName returns "@username", or "someone" if the user can't be loaded.
func (p *Plugin) posterName(userID string) string {
	if user, appErr := p.API.GetUser(userID); appErr == nil {
		return "@" + user.Username
	}
	return "someone"
}

// agoLink renders how long ago the original was posted, linked to the
// original post when its permalink can be built.
func (p *Plugin) agoLink(prev seenLink, post *model.Post) string {
	ago := humanizeAgo(time.Duration(post.CreateAt-prev.CreateAt) * time.Millisecond)

	siteURL := p.siteURL()
	if siteURL == "" {
		return ago
	}
	channel, appErr := p.API.GetChannel(post.ChannelId)
	if appErr != nil || channel.TeamId == "" {
		return ago // DMs/group messages have no team in their permalink path
	}
	team, appErr := p.API.GetTeam(channel.TeamId)
	if appErr != nil {
		return ago
	}
	return fmt.Sprintf("[%s](%s/%s/pl/%s)", ago, strings.TrimRight(siteURL, "/"), team.Name, prev.PostID)
}
