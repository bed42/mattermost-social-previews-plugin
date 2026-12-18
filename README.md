# Social Previews Plugin for Mattermost

> **Disclaimer:** This project was built with the guidance of a human developer and implemented primarily by [Claude Code](https://claude.com/claude-code) (Anthropic's AI coding assistant). I didn't have time to dev all of this by hand myself, but did have enough to guide Claude to do so! If LLM-assisted development is something you actively avoid, consider this your fair warning.

A Mattermost plugin that automatically displays rich previews for social media URLs. Supports **Mastodon**, **Bluesky**, **Twitter/X**, **Threads**, **TikTok**, **Instagram**, **Reddit**, and other **ActivityPub** servers (Pleroma, Akkoma, Mangane, GoToSocial, Friendica, Lemmy, Misskey). Works on all platforms including **web, desktop, iOS, and Android**.

## Features

- **Multi-platform** - Previews from Mastodon, Bluesky, Twitter/X, Threads, TikTok, Instagram, Reddit, and other ActivityPub servers
- **Generic link previews** - Fallback Open Graph previews for any URL not handled by a platform-specific handler
- **Cross-platform** - Works on all Mattermost clients (web, desktop, mobile)
- **Automatic detection** - Detects social media URLs and generates previews inline
- **Rich previews** - Shows author, avatar, content, images, web url previews and video links
- **Mastodon reply context** - Shows parent posts for Mastodon replies (both API replies and embedded quote links)
- **Repost shaming** - Calls out links that have already been posted in the same channel (see [Repost Shaming](#repost-shaming))
- **Zero-config defaults** - Works out of the box, with optional admin and per-channel controls for tighter scoping (see [Configuration](#configuration))
- **Privacy-friendly** - Only fetches public posts, no authentication required. Strips tracking params from urls.

## The Problem

The standard web preview Mattermost provides is usually pretty bad for Mastodon posts (attached thumbnail is tiny, the displayed text is limited and gets cut off and looks ugly) and doesn't preview anything at all for most of the other popular social media platforms. Given people share links to these around all the time, I wasn't happy with this and wanted to do better.

Mattermost's default Mastodon preview:

![Mattermost's default Mastodon preview](public/mastodon-mattermost.png)

This plugin's Mastodon preview:

![This plugin's Mastodon preview](public/mastodon-social-previews.png)

Mattermost did nothing with TikTok links. This plugin's Tiktok preview:

![This plugin's TikTok preview](public/tiktok-social-previews.png)

## How it Works

The plugin uses Mattermost's **message attachments** API (same approach as GitHub and Jira plugins):

1. When a user posts a message containing a supported social media URL
2. The plugin's `MessageWillBePosted` hook detects the URL
3. The plugin fetches the post data from the platform's public API or via oEmbed
4. A rich preview attachment is added to the post
5. All clients (web, desktop, mobile) display the preview

## Supported Platforms & URL Patterns

### Mastodon (and compatible: Pixelfed, Pleroma, etc.)

- `https://mastodon.social/@username/123456789`
- `https://fosstodon.org/users/username/statuses/123456789`
- `https://instance.tld/@username@other.instance/123456789` (federated)

### Bluesky

- `https://bsky.app/profile/username.bsky.social/post/abc123`

### Twitter / X

- `https://twitter.com/username/status/123456789`
- `https://x.com/username/status/123456789`

### Threads

- `https://www.threads.net/@username/post/abc123`

### TikTok

- `https://www.tiktok.com/@username/video/123456789`

### Instagram

- `https://www.instagram.com/p/abc123/`
- `https://www.instagram.com/reel/abc123/`

### Reddit

- `https://www.reddit.com/r/subreddit/comments/abc123/post_slug/`
- `https://old.reddit.com/r/subreddit/comments/abc123/` (also `np.`, `new.`, no subdomain)
- `https://redd.it/abc123` (short link)
- `https://www.reddit.com/r/subreddit/s/xxxxxxxxxx` (mobile share link — resolved via HTTP redirect)

Comment permalinks (`/comments/<id>/<slug>/<commentid>/`) preview the parent post — matching Slack's behavior.

### Other ActivityPub Servers

- `https://instance/objects/<uuid>` and `https://instance/notice/<id>` (Pleroma, Akkoma, Mangane, Soapbox)
- `https://instance/@user/statuses/<ULID>` (GoToSocial)
- `https://instance/display/<guid>` (Friendica)
- `https://instance/post/<n>`, `https://instance/comment/<n>` (Lemmy, PieFed, Mbin)

These are fetched directly as ActivityStreams JSON (`Accept: application/activity+json`), and the author is looked up from `attributedTo`. If a Mastodon-style URL (e.g. Misskey `/notes/<id>`) fails via the Mastodon API, the plugin retries it as ActivityPub. Servers that require signed fetches ("authorized fetch") can't be previewed; `/post/` and `/comment/` URLs that turn out not to be ActivityPub fall back to a normal link preview.

### Generic Links (Fallback)

Any other URL not matching a platform above will get a fallback preview using Open Graph meta tags (`og:title`, `og:description`, `og:image`), with `<title>` and `<meta name="description">` as secondary fallbacks. This covers news sites, blogs, and other websites that Mattermost's built-in preview may not handle well.

For sites behind bot protection (e.g. Cloudflare), the plugin uses a well-known link-preview User-Agent to increase compatibility. If direct fetching still fails (e.g. DataDome-protected sites like NYT), the plugin falls back to [noembed.com](https://noembed.com) for metadata extraction.

Internal Mattermost links (matching the server's SiteURL) are automatically excluded — Mattermost handles its own permalink rendering natively.

## Repost Shaming

When someone posts a link that has already been posted in the same channel, the plugin's **social-previews** bot replies:

> SHAME, this link was posted by @alice [2 weeks ago](#)
> ![shame](https://bed.wtf/g/QBXk.gif)

"2 weeks ago" links to the original post. The repost itself still goes through as normal, with its preview. If the original was in a thread, the notice goes in the same thread, and several repeated links in one post get one combined notice.

How links are matched:

- **Any link counts**, not just social media posts. Links in `code` formatting and links to the Mattermost server itself (permalinks) are ignored.
- **Domain + path + query parameters.** Tracking parameters (`utm_*`, `fbclid`, `si`, `igshid`, …), `http`/`https`, `www.`/`m.` prefixes, trailing slashes, `#fragments` and parameter order are ignored, so `https://www.example.com/story/?utm_source=x` matches `http://example.com/story`.
- **Short links are resolved.** Shortener links (`vt.tiktok.com`, `t.co`, `bit.ly`, `tinyurl.com`, `amzn.to`, `lnkd.in`, …) and share links (Reddit `/r/sub/s/…`, TikTok `/t/…`, Facebook `/share/…`) are followed to their destination, so they match the full link. Only the shortener's redirect is followed, never the destination page.
- **Platform URL variants are unified.** `youtu.be/ID`, `youtube.com/watch?v=ID`, Shorts and Live links are the same video; `redd.it/ID` and any `reddit.com/r/…/comments/ID/…` are the same post; `twitter.com`, `x.com`, `mobile.twitter.com` and fxtwitter are the same tweet; Instagram `/reel/` and `/p/` are the same post; TikTok `/photo/` and `/video/` are the same TikTok.
- **GIFs are never shamed**: `.gif` links and anything on Giphy or Tenor.
- **Reposting your own link isn't shamed.** Only someone else reposting it is.
- **The first poster stays the reference** for every later repost, unless their post is deleted, in which case the next post of that link takes over.
- Reposts aren't checked in [excluded channels](#excluded-channels).

The feature is **on by default**. Admins can turn it off with **Shame Reposted Links** under **System Console > Plugins > Social Previews**.

### Backfilling channel history

The plugin remembers links as they are posted, so links posted before repost shaming was enabled aren't known. A system admin can fix that per channel by running, in the channel:

```
/social-previews backfill
```

This scans the channel's whole history in the background and records who first posted each link. It doesn't post any notices for repeats already in the history. When it's done, you get a private message with the number of posts scanned and links recorded. Short links in the history are resolved a few per second, so a channel with many of them takes a little longer. Running it again is safe: a record is only replaced if an earlier post of the link is found.

## HEIC Image Conversion

iPhones save photos as HEIC, which the iOS app can display but the web and desktop apps can't. When **Convert HEIC Images to JPEG** is enabled (the default; System Console → Plugins → Social Previews), HEIC/HEIF attachments are converted to JPEG as the post is created, and the JPEG replaces the original on the post so every client shows it inline with a thumbnail.

- Decoding is pure Go (WASM, no cgo), so speed depends heavily on the server's CPU (see [timing](#conversion-timing) below).
- JPEG quality is 90: visually indistinguishable, typically 1.5-3× the size of the HEIC original.
- EXIF metadata (including GPS location) is not carried over; orientation is applied to the pixels.
- iOS sometimes saves JPEGs under a `.heic` name; these are detected by content and just renamed to `.jpg`, with no re-encoding.
- Only the poster's own uploads are converted. If conversion fails, the original HEIC is left attached.
- The poster gets a private status message ("Converting HEIC image..., please wait") as soon as a HEIC is found, updated to say what was converted or renamed (or why it failed) when done. Decoding a 24MP iPhone photo can take several seconds on a modest server, during which the post is held.
- About 2 seconds after posting, the plugin re-saves the post unchanged so the poster's own client swaps its local `.heic` for the converted file (it isn't marked as edited).
- The original HEIC stays in file storage, unattached (the plugin API can't delete files).

### Conversion timing

The post is held while its HEIC attachments are converted, so this is the delay the poster sees before their message appears:

| Machine | Image | Time |
|---|---|---|
| Apple M3 Max (14 cores), local dev | 12MP HEIC (4032×3024) | ~0.2 s (decode + JPEG encode only) |
| Budget VPS: 4 vCPU "Common KVM Processor" @ 2.0 GHz, 10 GB RAM, swapping heavily | Real 24MP iPhone 16 photos | ~5 s (read + decode + encode + upload) |
| Any machine | JPEG saved under a `.heic` name | Milliseconds (renamed, not re-encoded) |

The VPS figures come from production logs (4.9 s and 5.2 s for two photos) on a server that was using about 3 GB of swap at the time; a server with free memory should do noticeably better. Decoding a 24MP photo needs a few hundred MB of working memory, so memory pressure matters as much as CPU speed.



Each preview displays (where available per platform):

- **Author information** - Display name, username, and avatar
- **Post content** - Text content with HTML formatting converted to plain text
- **Media** - Images or video thumbnails (if present)
- **Poll information** - Poll vote count and status (Mastodon, Bluesky, ActivityPub)
- **Engagement counts** - Score and comment count shown in the footer (Reddit)
- **Subreddit branding** - Reddit previews show the community icon and `r/subreddit` name in the author row
- **NSFW handling** - Reddit posts marked `over_18` get a 🔞 prefix on the title and have their preview image suppressed
- **Link** - Click-through to the original post
- **URL Previews** - If a post contains a link to a url, it will fetch a preview for that url too
- **Reply context** - For Mastodon replies, shows the parent post being replied to
- **Embedded links** - Mastodon posts containing links to other Mastodon posts (e.g. quote-style "RE:" posts) will also preview the linked post

## Installation

Requirements:

- Go 1.21 or higher
- Node.js 16+ and npm 8+
- Make

```bash
# Clone the repository
git clone https://github.com/bed/mattermost-social-previews-plugin.git
cd mattermost-social-previews-plugin

# Build the plugin
make

# The plugin bundle will be created at:
# dist/social-previews-1.0.0.tar.gz
```

1. Go to **System Console > Plugins > Management**
2. Click **Upload Plugin**
3. Select the downloaded `.tar.gz` file
4. Click **Enable** on the plugin

## Usage

Simply post a social media URL in any channel or direct message:

```txt
Check out this post: https://mastodon.social/@someone/123456789
Look at this: https://bsky.app/profile/someone.bsky.social/post/abc123
```

The plugin will automatically add a rich preview below your message.

## Configuration

All configuration is optional — the plugin generates previews everywhere by default. The following controls are available under **System Console > Plugins > Social Previews**:

### Disabled Domains

A newline- or comma-separated list of hostnames that should never generate a preview. Matching is case-insensitive and includes all subdomains — entering `example.com` also blocks `news.example.com`.

Useful for internal hosts, paywalled sites you don't want auto-fetched, or platforms whose preview output you find noisy.

### Excluded Channels

A newline- or comma-separated list of channel IDs where the plugin will skip preview generation entirely. When a channel is on this list, the plugin also suppresses Mattermost's built-in link unfurler for any message that contains a URL, so the channel stays preview-free regardless of who would have rendered the link.

### Per-channel toggle via slash command

Channel admins (or anyone, depending on your command permissions) can flip previews on or off in the current channel without touching the System Console:

```
/social-previews disable   # turn previews off in this channel
/social-previews enable    # turn them back on
/social-previews status    # check current state
```

System admins can also run `/social-previews backfill` to scan the channel's history for [repost shaming](#backfilling-channel-history).

Toggles made via the slash command are stored separately from the System Console list and combined with it — a channel is excluded if **either** source lists it. If a channel is excluded via the System Console, the slash command will tell you that an admin must remove it there.

## Limitations

1. **Public posts only** - The plugin can only preview public posts (no authentication)
2. **First image only** - Only the first image attachment is shown in the preview. Additional ones are detected with links provided.
3. **Video links** - Videos do not work for inline playback. A direct link is provided instead to watch in your browser.
4. **Rate limits** - Social media platforms may rate limit requests
5. **Layout constraints** - Preview layout is constrained by Mattermost's attachment format
6. **Repost history** - Repost shaming only knows links posted since it was enabled, unless `/social-previews backfill` is run in a channel
7. **Platform API changes** - Third-party APIs may change without notice
8. **Bot protection** - Some sites use advanced bot protection (e.g. DataDome) that blocks all server-side requests regardless of User-Agent. The noembed.com fallback covers many of these (e.g. NYT), but sites without oEmbed support that also block scraping will not get previews

## Architecture

### Server Component (Go)

| File | Role |
| ---- | ---- |
| [server/plugin.go](server/plugin.go) | Main plugin with `MessageWillBePosted` hook |
| [server/mastodon.go](server/mastodon.go) | Mastodon API client and attachment builder |
| [server/bluesky.go](server/bluesky.go) | Bluesky AT Protocol client and attachment builder |
| [server/twitter.go](server/twitter.go) | Twitter/X preview via FxTwitter API |
| [server/threads.go](server/threads.go) | Threads preview via oEmbed |
| [server/tiktok.go](server/tiktok.go) | TikTok preview via video page data, oEmbed fallback |
| [server/instagram.go](server/instagram.go) | Instagram preview via oEmbed |
| [server/reddit.go](server/reddit.go) | Reddit preview via public JSON API; resolves `/s/` share-link redirects |
| [server/repost.go](server/repost.go) | Repost shaming: link matching, short-link resolution and the notice |
| [server/backfill.go](server/backfill.go) | `/social-previews backfill`: records links from a channel's history |
| [server/opengraph.go](server/opengraph.go) | Generic fallback preview via Open Graph meta tags + noembed.com fallback |
| [server/types.go](server/types.go) | Mastodon API data structures |
| [server/url_utils.go](server/url_utils.go) | URL pattern matching and parsing |
| [server/configuration.go](server/configuration.go) | Plugin configuration management |

## Development

### Running Tests

```bash
# Run all tests
make test

# Run Go server tests only
make test-server
```

### Deploying for Development

If your Mattermost server is running locally:

```bash
export MM_SERVICESETTINGS_SITEURL=http://localhost:8065
export MM_ADMIN_TOKEN=your-admin-token
make deploy
```

### Debugging

Enable plugin debug logging in Mattermost:

1. Go to **System Console > Environment > Logging**
2. Set **File Log Level** to `DEBUG`
3. Check logs at `/var/log/mattermost/mattermost.log`

Look for log entries prefixed with `social-previews`

## License

This project is licensed under the MIT License - see the LICENSE file for details.
