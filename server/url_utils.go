package main

import (
	"net/url"
	"regexp"
	"strings"
)

// Patterns for stripping backtick-wrapped content (code blocks and inline code)
var codeBlockPattern = regexp.MustCompile("(?s)```.*?```")
var inlineCodePattern = regexp.MustCompile("`[^`]+`")

// stripBacktickContent removes content inside backticks (both inline code
// and code blocks) to prevent URL extraction from code-formatted text.
func stripBacktickContent(text string) string {
	// Strip triple-backtick code blocks first (they may contain single backticks)
	text = codeBlockPattern.ReplaceAllString(text, "")
	// Then strip inline code
	text = inlineCodePattern.ReplaceAllString(text, "")
	return text
}

// Mastodon URL patterns:
// Pattern 1: https://instance.domain/@username/123456
// Pattern 2: https://instance.domain/users/username/statuses/123456
// Pattern 3: https://instance.domain/@username@other.instance/123456 (federated)
var mastodonPatterns = []*regexp.Regexp{
	regexp.MustCompile(`https?://([^/\s]+)/@([a-zA-Z0-9_]+)/(\d+)`),
	regexp.MustCompile(`https?://([^/\s]+)/users/([a-zA-Z0-9_]+)/statuses/(\d+)`),
	regexp.MustCompile(`https?://([^/\s]+)/@([a-zA-Z0-9_]+)@[^/\s]+/(\d+)`),
	// Iceshrimp.NET and similar: https://instance.domain/notes/alphanumericID
	regexp.MustCompile(`https?://([^/\s]+)/notes/([a-zA-Z0-9]+)`),
}

// Threads URL pattern: https://threads.net/@username/post/SHORTCODE or threads.com
var threadsPattern = regexp.MustCompile(`https?://(?:www\.)?threads\.(?:net|com)/@[a-zA-Z0-9_.]+/post/[a-zA-Z0-9_-]+`)

// extractThreadsURLs finds all Threads URLs in the given text
func extractThreadsURLs(text string) []string {
	urls := []string{}
	seen := make(map[string]bool)

	matches := threadsPattern.FindAllString(text, -1)
	for _, match := range matches {
		if !seen[match] {
			urls = append(urls, match)
			seen[match] = true
		}
	}

	return urls
}

// Patterns for extracting instance URL and status ID
var mastodonExtractPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^(https?://[^/]+)/@[^/]+/(\d+)`),
	regexp.MustCompile(`^(https?://[^/]+)/users/[^/]+/statuses/(\d+)`),
	regexp.MustCompile(`^(https?://[^/]+)/notes/([a-zA-Z0-9]+)`),
}

// extractMastodonURLs finds all Mastodon URLs in the given text
func extractMastodonURLs(text string) []string {
	urls := []string{}
	seen := make(map[string]bool)

	for _, pattern := range mastodonPatterns {
		matches := pattern.FindAllString(text, -1)
		for _, match := range matches {
			// Avoid duplicates
			if !seen[match] {
				urls = append(urls, match)
				seen[match] = true
			}
		}
	}

	return urls
}

// genericURLPattern matches http/https URLs in text
var genericURLPattern = regexp.MustCompile(`https?://[^\s<>"]+`)

// isExcludedURL checks if a URL should be excluded by checking if it matches or
// starts with any of the excluded URLs (handles query params/fragments on the same base URL).
func isExcludedURL(url string, excludeURLs []string) bool {
	for _, excluded := range excludeURLs {
		if url == excluded {
			return true
		}
		base := strings.TrimRight(excluded, "/")
		if strings.HasPrefix(url, base+"/") || strings.HasPrefix(url, base+"?") {
			return true
		}
	}
	return false
}

// isDomainDisabled reports whether rawURL's host matches (or is a subdomain of)
// any entry in disabledDomains. Entries are expected pre-lowercased and trimmed.
func isDomainDisabled(rawURL string, disabledDomains []string) bool {
	if len(disabledDomains) == 0 {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, d := range disabledDomains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// filterDisabledDomains returns urls with disabled-domain entries removed.
func filterDisabledDomains(urls []string, disabledDomains []string) []string {
	if len(disabledDomains) == 0 {
		return urls
	}
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if !isDomainDisabled(u, disabledDomains) {
			out = append(out, u)
		}
	}
	return out
}

// extractGenericURLs finds all URLs in text that aren't in the excludeURLs list.
// URLs matching the siteURL prefix (the Mattermost server's own URL) are also excluded.
func extractGenericURLs(text string, excludeURLs []string, siteURL string) []string {
	urls := []string{}
	seen := make(map[string]bool)

	matches := genericURLPattern.FindAllString(text, -1)
	for _, match := range matches {
		// Strip trailing punctuation that's likely not part of the URL
		match = strings.TrimRight(match, ".,;:!?)")
		if !seen[match] && !isExcludedURL(match, excludeURLs) && (siteURL == "" || !strings.HasPrefix(match, siteURL)) {
			urls = append(urls, match)
			seen[match] = true
		}
	}

	return urls
}

// trackingParams is the denylist of query parameter names considered tracking/analytics.
var trackingParams = map[string]bool{
	// UTM campaign tracking
	"utm_source":   true,
	"utm_medium":   true,
	"utm_campaign": true,
	"utm_term":     true,
	"utm_content":  true,
	// Facebook / Meta
	"fbclid":    true,
	"fb_ref":    true,
	"fb_source": true,
	// Google Ads
	"gclid":  true,
	"gclsrc": true,
	"dclid":  true,
	"gbraid": true,
	"wbraid": true,
	// Twitter / X
	"s": true,
	"t": true,
	// YouTube / Spotify share links
	"si": true,
	// Instagram
	"igsh":   true,
	"igshid": true,
	// Referral tracking
	"ref":     true,
	"ref_src": true,
	"ref_url": true,
	// Microsoft / Bing
	"msclkid": true,
	// Mailchimp
	"mc_cid": true,
	"mc_eid": true,
}

// stripTrackingParams removes known tracking query parameters from a URL string.
// Returns the original string unchanged if parsing fails or no tracking params are found.
func stripTrackingParams(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	if len(q) == 0 {
		return rawURL
	}
	changed := false
	for key := range q {
		if trackingParams[strings.ToLower(key)] {
			q.Del(key)
			changed = true
		}
	}
	if !changed {
		return rawURL
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// cleanMessageURLs finds URLs in the message text that contain tracking params
// and returns a map from original URL to cleaned URL.
func cleanMessageURLs(message string) map[string]string {
	replacements := map[string]string{}
	matches := genericURLPattern.FindAllString(message, -1)
	for _, match := range matches {
		match = strings.TrimRight(match, ".,;:!?)")
		clean := stripTrackingParams(match)
		if clean != match {
			replacements[match] = clean
		}
	}
	return replacements
}

// parseMastodonURL extracts the instance URL and status ID from a Mastodon URL
// Returns: (instanceURL, statusID, ok)
func parseMastodonURL(url string) (string, string, bool) {
	// Remove trailing slash if present
	url = strings.TrimRight(url, "/")

	for _, pattern := range mastodonExtractPatterns {
		matches := pattern.FindStringSubmatch(url)
		if len(matches) == 3 {
			return matches[1], matches[2], true
		}
	}
	return "", "", false
}
