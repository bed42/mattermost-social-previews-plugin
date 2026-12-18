# Social Previews Plugin for Mattermost

## What It Does

A Mattermost plugin that automatically generates rich previews when users post social media URLs. It intercepts messages via the `MessageWillBePosted` hook, detects URLs from supported platforms, fetches post data from public APIs or oEmbed endpoints, and renders formatted SlackAttachments with the post content.

## Supported Platforms

- **Mastodon** (and compatible: Pixelfed, Pleroma, etc.) - via Mastodon public API (`/api/v1/statuses/{id}`)
- **Bluesky** - via AT Protocol public API
- **Twitter/X** - via FxTwitter API
- **Threads** - via oEmbed
- **TikTok** - via video page rehydration JSON (`__UNIVERSAL_DATA_FOR_REHYDRATION__`); oEmbed fallback (TikTok oEmbed stopped returning title/author/thumbnail in Oct 2026)
- **Instagram** - via oEmbed
- **Reddit** - via Reddit public JSON API (`/comments/{id}.json?sr_detail=1&raw_json=1`)
- **Other ActivityPub** (Pleroma/Akkoma/Mangane, GoToSocial, Friendica, Lemmy/PieFed, Misskey fallback) - via ActivityStreams JSON content negotiation (`Accept: application/activity+json`), author fetched from `attributedTo`
- **YouTube** - via oEmbed (direct page scraping deliberately avoided: YouTube serves bots a metadata-free shell page localized to the server IP's country)

## Features

- **Rich previews**: Author info (name, avatar, profile link), post content (HTML stripped to plain text)
- **Media support**: First image shown inline; video thumbnails; links to all attachments when multiple exist
- **Poll display**: Vote counts and expiration status (Mastodon, Bluesky)
- **Link preview cards**: Open Graph metadata (title, description, image) for URLs shared in posts
- **HEIC conversion**: HEIC/HEIF attachments converted to JPEG (quality 90) in `MessageWillBePosted` (setting `ConvertHEIC`, default on). Done at post time, not in `FileWillBeUploaded`, because the server ignores a replacement FileInfo from that hook on the streaming upload path. `MessageHasBeenPosted` then re-saves the post unchanged (after `heicRefreshDelay`) because the poster's client otherwise keeps showing its optimistic `.heic` until reload
- **Repost shaming**: `MessageHasBeenPosted` records the first post of every link per channel in KV (canonical host+path+query, tracking params stripped, short links resolved, platform URL variants unified; .gif links and Giphy/Tenor excluded). On a repeat by someone other than the original poster, the `social-previews` bot posts "SHAME, this link was posted by @user N weeks ago" + gif (setting `ShameReposts`, default on). `/social-previews backfill` (system admins) scans a channel's history to seed the records
- **Cross-instance**: Works with any Mastodon-compatible instance
- **Public-only**: No authentication required; only previews public posts

## Key Files

| File | Role |
| ------ | ------ |
| `server/plugin.go` | Entry point; `MessageWillBePosted` hook, `OnActivate`/`OnDeactivate` lifecycle |
| `server/mastodon.go` | Mastodon API client, HTML stripping (`stripHTML`), attachment builder |
| `server/bluesky.go` | Bluesky AT Protocol client and attachment builder |
| `server/twitter.go` | Twitter/X preview via FxTwitter API |
| `server/threads.go` | Threads preview via oEmbed |
| `server/tiktok.go` | TikTok preview via video page JSON, oEmbed fallback |
| `server/instagram.go` | Instagram preview via oEmbed |
| `server/reddit.go` | Reddit preview via public JSON API; subreddit icon, score, comment count |
| `server/activitypub.go` | Generic ActivityPub object/actor fetch + attachment builder; also fallback when Mastodon API fails |
| `server/heic.go` | HEIC→JPEG conversion of post attachments via `gen2brain/heic` (WASM, CGO-free) |
| `server/repost.go` | Repost detection: link canonicalization, short-link resolution, shame notice |
| `server/backfill.go` | `/social-previews backfill`: seeds repost records from channel history |
| `server/youtube.go` | YouTube preview via oEmbed |
| `server/types.go` | Mastodon API data structures (`MastodonStatus`, `MastodonAccount`, `MastodonMedia`, etc.) |
| `server/url_utils.go` | Regex-based URL detection and parsing for Mastodon URLs |
| `server/api.go` | HTTP API routes (minimal - `/api/v1/hello`) |
| `plugin.json` | Plugin manifest (ID: `social-previews`, min Mattermost 7.0.0) |

## URL Patterns Matched

- Mastodon: `https://instance.domain/@username/123456`, `/users/username/statuses/123456`, federated
- Bluesky: `https://bsky.app/profile/handle/post/rkey`
- Twitter/X: `https://twitter.com/user/status/id`, `https://x.com/user/status/id`
- Threads: `https://www.threads.net/@user/post/id`
- TikTok: `https://www.tiktok.com/@user/video/id`
- Instagram: `https://www.instagram.com/p/id/`, `/reel/id/`
- Reddit: `https://(www|old|np|new).reddit.com/r/sub/comments/id/[slug/]`, `https://redd.it/id`
- ActivityPub: `/objects/{uuid}`, `/notice/{id}` (Pleroma/Akkoma/Mangane), `/@user/statuses/{ULID}` (GoToSocial), `/display/{guid}` (Friendica), `/post/{n}`, `/comment/{n}` (Lemmy etc.; falls back to OG if not AP)
- YouTube: `https://(www|m).youtube.com/watch?v=id`, `https://youtu.be/id`, `/shorts/id`, `/live/id`

## Build

- `make` — lint + test + dist
- `make server` — compile Go
- `make test` — run all tests
- `make dist` — bundle plugin
- `make deploy` — deploy to Mattermost instance

# Agents: Mandatory: use td usage --new-session to see open work

# Agents: Before context ends, ALWAYS run

td handoff <issue-id> --done "..." --remaining "..." --decision "..." --uncertain "..."
