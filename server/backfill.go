package main

import (
	"fmt"
	"net/url"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// backfillPageSize is how many posts are read per page of channel history.
const backfillPageSize = 200

// backfillShortLinkDelay spaces out short-link lookups during a backfill so a
// channel full of short links doesn't hammer the shorteners. Override in tests.
var backfillShortLinkDelay = 250 * time.Millisecond

// backfillResult summarizes a channel backfill.
type backfillResult struct {
	posts int // posts scanned
	links int // links newly recorded (or moved to an earlier post)
}

// backfillChannel reads a channel's whole history and records the first post
// of every link, so reposts of links posted before the repost check existed
// are caught. It never posts repost notices for history.
func (p *Plugin) backfillChannel(channelID string) (backfillResult, error) {
	var res backfillResult
	siteURL := p.siteURL()

	resolved := map[string]string{}
	resolve := func(raw string) string {
		if v, ok := resolved[raw]; ok {
			return v
		}
		if u, err := url.Parse(raw); err == nil && isShortLink(u) {
			time.Sleep(backfillShortLinkDelay)
		}
		v := resolveShortLink(raw)
		resolved[raw] = v
		return v
	}

	earliest := map[string]seenLink{}
	scanned := map[string]bool{}
	for page := 0; ; page++ {
		list, appErr := p.API.GetPostsForChannel(channelID, page, backfillPageSize)
		if appErr != nil {
			return res, fmt.Errorf("failed to read channel history: %w", appErr)
		}
		if list == nil || len(list.Order) == 0 {
			break
		}
		for _, id := range list.Order {
			post := list.Posts[id]
			// Pages can overlap if posts arrive mid-backfill.
			if post == nil || scanned[id] || post.DeleteAt != 0 || post.UserId == p.botUserID || post.IsSystemMessage() {
				continue
			}
			scanned[id] = true
			res.posts++
			for _, link := range canonicalLinks(post.Message, siteURL, resolve) {
				if first, ok := earliest[link]; !ok || post.CreateAt < first.CreateAt {
					earliest[link] = seenLink{PostID: post.Id, UserID: post.UserId, CreateAt: post.CreateAt}
				}
			}
		}
	}

	for link, first := range earliest {
		key := repostKey(channelID, link)
		if prev, ok := p.loadSeenLink(key); ok {
			if prev.PostID == first.PostID {
				continue
			}
			if prev.CreateAt <= first.CreateAt && p.postExists(prev.PostID) {
				continue // already recorded with the same or an earlier post
			}
		}
		p.saveSeenLink(key, first)
		res.links++
	}
	return res, nil
}

// handleBackfill starts a background backfill of the current channel and
// reports the outcome to the user in an ephemeral message.
func (p *Plugin) handleBackfill(args *model.CommandArgs) *model.CommandResponse {
	if !p.API.HasPermissionTo(args.UserId, model.PermissionManageSystem) {
		return ephemeral("Only system admins can run `/social-previews backfill`.")
	}
	if !p.getConfiguration().ShameReposts {
		return ephemeral("Repost detection is turned off (System Console → Plugins → Social Previews → Shame Reposted Links), so there's nothing to backfill.")
	}
	if p.isChannelExcluded(args.ChannelId) {
		return ephemeral("Social previews are disabled in this channel, so reposts aren't checked here and there's nothing to backfill.")
	}
	if _, running := p.backfillsRunning.LoadOrStore(args.ChannelId, true); running {
		return ephemeral("A backfill is already running in this channel.")
	}

	userID, channelID := args.UserId, args.ChannelId
	go func() {
		defer p.backfillsRunning.Delete(channelID)
		start := time.Now()
		res, err := p.backfillChannel(channelID)

		msg := fmt.Sprintf("Repost backfill finished in %s: scanned %d posts and recorded %d links. Reposts of links from this channel's history will now be called out.",
			time.Since(start).Round(time.Second), res.posts, res.links)
		if err != nil {
			p.API.LogError("SOCIAL PREVIEWS: Backfill failed", "channel_id", channelID, "error", err.Error())
			msg = fmt.Sprintf("Repost backfill stopped after scanning %d posts: %s", res.posts, err.Error())
		} else {
			p.API.LogInfo("SOCIAL PREVIEWS: Backfill finished", "channel_id", channelID, "posts", res.posts, "links", res.links)
		}
		p.API.SendEphemeralPost(userID, &model.Post{ChannelId: channelID, Message: msg})
	}()

	return ephemeral("Started backfilling repost history for this channel. You'll get a message here when it's done.")
}
