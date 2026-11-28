package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"wordlawn"
)

const (
	// DefaultFullDumpURL points to English Wikipedia latest-revision full article XML dumps.
	DefaultFullDumpURL = "https://dumps.wikimedia.org/enwiki/"
	// DefaultPageTitlesURL points to Wikimedia pagetitles dumps (title-only mode).
	DefaultPageTitlesURL = "https://dumps.wikimedia.org/other/pagetitles/"
)

var (
	dateDirRe             = regexp.MustCompile(`^([0-9]{8})/?$`)
	dateInNameRe          = regexp.MustCompile(`([0-9]{8})`)
	enwikiPageTitleRe     = regexp.MustCompile(`^enwiki-[0-9]+-all-titles-in-ns[^/]*$`)
	anyPageTitleRe        = regexp.MustCompile(`^[a-z0-9_-]+-[0-9]+-all-titles-in-ns[^/]*$`)
	articlesShardRe       = regexp.MustCompile(`^([a-z0-9_-]+)-(?:[0-9]+|latest)-pages-articles([0-9]+)\.xml-p[0-9]+p[0-9]+\.(?:bz2|gz)$`)
	articlesMultiShardRe  = regexp.MustCompile(`^([a-z0-9_-]+)-(?:[0-9]+|latest)-pages-articles-multistream([0-9]+)\.xml-p[0-9]+p[0-9]+\.(?:bz2|gz)$`)
	articlesSingleRe      = regexp.MustCompile(`^([a-z0-9_-]+)-(?:[0-9]+|latest)-pages-articles\.xml(?:\.(?:bz2|gz))?$`)
	articlesMultiSingleRe = regexp.MustCompile(`^([a-z0-9_-]+)-(?:[0-9]+|latest)-pages-articles-multistream\.xml(?:\.(?:bz2|gz))?$`)
	hrefRe                = regexp.MustCompile(`(?i)href\s*=\s*"([^"]+)"`)
	wikiPrefixRe          = regexp.MustCompile(`^([a-z0-9_]+wiki[a-z]*)-`)
)

// ValidateURL checks that raw is a valid http or https URL with a non-empty host.
func ValidateURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("URL cannot be empty")
	}
	if strings.ContainsAny(trimmed, " \t\r\n") {
		return "", fmt.Errorf("URL cannot contain whitespace")
	}
	u, err := url.ParseRequestURI(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("URL scheme must be http or https")
	}
	if u.Host == "" {
		return "", fmt.Errorf("URL must include a host")
	}
	host := u.Hostname()
	if host == "" || (!strings.Contains(host, ".") && host != "localhost") {
		return "", fmt.Errorf("URL host %q is not a valid domain", host)
	}
	return trimmed, nil
}

// ValidateEmail checks that raw is a valid bare email address.
func ValidateEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("email cannot be empty")
	}
	if strings.ContainsAny(trimmed, " \t\r\n<>") {
		return "", fmt.Errorf("email must be a bare address without spaces or angle brackets")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid email address: %w", err)
	}
	if addr.Address != trimmed {
		return "", fmt.Errorf("email must be a bare address (e.g. user@example.com)")
	}
	at := strings.LastIndex(addr.Address, "@")
	if at <= 0 || !strings.Contains(addr.Address[at+1:], ".") {
		return "", fmt.Errorf("email domain must contain a '.'")
	}
	return addr.Address, nil
}

// FormatUserAgent builds a Wikimedia User-Agent Policy compliant header value.
func FormatUserAgent(contactURL, email string) string {
	return fmt.Sprintf("WordlawnDictionary/%s (%s; %s)", wordlawn.Version, contactURL, email)
}

// PromptUserAgent prompts for a validated contact URL and email address to form the User-Agent.
func PromptUserAgent(r *bufio.Reader, out io.Writer) (string, error) {
	fmt.Fprintln(out, "Wikimedia User-Agent Policy requires a contact URL and email address.")

	var contactURL string
	for {
		fmt.Fprint(out, "Enter your contact URL (e.g. https://example.com): ")
		line, err := r.ReadString('\n')
		if err != nil && len(line) == 0 {
			return "", fmt.Errorf("failed to read URL: %w", err)
		}
		v, valErr := ValidateURL(line)
		if valErr == nil {
			contactURL = v
			break
		}
		fmt.Fprintf(out, "Invalid URL: %v\n", valErr)
		if err != nil {
			return "", fmt.Errorf("failed to read URL: %w", err)
		}
	}

	var email string
	for {
		fmt.Fprint(out, "Enter your contact email (e.g. you@example.com): ")
		line, err := r.ReadString('\n')
		if err != nil && len(line) == 0 {
			return "", fmt.Errorf("failed to read email: %w", err)
		}
		v, valErr := ValidateEmail(line)
		if valErr == nil {
			email = v
			break
		}
		fmt.Fprintf(out, "Invalid email: %v\n", valErr)
		if err != nil {
			return "", fmt.Errorf("failed to read email: %w", err)
		}
	}

	return FormatUserAgent(contactURL, email), nil
}

// DumpPlan describes resolved remote dump files ready for user confirmation and sequential download.
type DumpPlan struct {
	URLs       []string
	Date       string
	WikiPrefix string
	Mode       string
}

// WikimediaClient enforces Wikimedia Terms of Use: identifying User-Agent header,
// strictly one HTTP download/request at a time (no parallel downloads), polite pacing,
// and Retry-After handling for 429/503 responses.
type WikimediaClient struct {
	HTTP         *http.Client
	UserAgent    string
	RequestDelay time.Duration

	reqMu      sync.Mutex
	lastReqEnd time.Time
	inFlight   atomic.Int32
	maxActive  atomic.Int32
}

// NewWikimediaClient creates a single-stream Wikimedia HTTP client with polite 1-second request pacing.
func NewWikimediaClient(userAgent string) *WikimediaClient {
	return &WikimediaClient{
		HTTP: &http.Client{
			Timeout: 0, // Large dump streams rely on transport dial/header timeouts, not whole-body timeout.
			Transport: &http.Transport{
				MaxIdleConns:          1,
				MaxIdleConnsPerHost:   1,
				MaxConnsPerHost:       1,
				ResponseHeaderTimeout: 60 * time.Second,
			},
		},
		UserAgent:    userAgent,
		RequestDelay: time.Second,
	}
}

// MaxConcurrentRequests returns the peak number of concurrent HTTP requests observed by this client.
func (c *WikimediaClient) MaxConcurrentRequests() int32 {
	return c.maxActive.Load()
}

// doSerialized executes fn while holding reqMu so only one Wikimedia HTTP transfer is ever active.
func (c *WikimediaClient) doSerialized(ctx context.Context, rawURL string, consume func(*http.Response) error) error {
	if strings.TrimSpace(c.UserAgent) == "" {
		return fmt.Errorf("User-Agent header is required by Wikimedia Terms of Use")
	}

	c.reqMu.Lock()
	defer c.reqMu.Unlock()

	if c.RequestDelay > 0 && !c.lastReqEnd.IsZero() {
		wait := c.RequestDelay - time.Since(c.lastReqEnd)
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}

	const maxAttempts = 4
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		cur := c.inFlight.Add(1)
		for {
			prev := c.maxActive.Load()
			if cur <= prev || c.maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			c.inFlight.Add(-1)
			return err
		}
		req.Header.Set("User-Agent", c.UserAgent)

		resp, err := c.HTTP.Do(req)
		if err != nil {
			c.inFlight.Add(-1)
			c.lastReqEnd = time.Now()
			return err
		}

		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && attempt+1 < maxAttempts {
			backoff := parseRetryAfter(resp.Header.Get("Retry-After"), time.Duration(attempt+1)*5*time.Second)
			_ = resp.Body.Close()
			c.inFlight.Add(-1)
			c.lastReqEnd = time.Now()

			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			c.inFlight.Add(-1)
			c.lastReqEnd = time.Now()
			return fmt.Errorf("HTTP %d for %s", resp.StatusCode, rawURL)
		}

		consumeErr := consume(resp)
		_ = resp.Body.Close()
		c.inFlight.Add(-1)
		c.lastReqEnd = time.Now()
		return consumeErr
	}
	return fmt.Errorf("request to %s exhausted retries", rawURL)
}

func parseRetryAfter(header string, fallback time.Duration) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return fallback
	}
	if secs, err := strconv.Atoi(header); err == nil && secs > 0 {
		if secs > 120 {
			secs = 120
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(header); err == nil {
		if d := time.Until(t); d > 0 && d <= 2*time.Minute {
			return d
		}
	}
	return fallback
}

// IsHistoryDumpURL reports whether a URL or filename refers to a full-history dump.
func IsHistoryDumpURL(rawURL string) bool {
	lower := strings.ToLower(rawURL)
	return strings.Contains(lower, "meta-history") ||
		strings.Contains(lower, "pages-meta-history") ||
		strings.Contains(lower, "stub-meta-history")
}

// ResolveDumpURLs resolves a base Wikimedia index URL or direct dump file URL into a DumpPlan.
func (c *WikimediaClient) ResolveDumpURLs(ctx context.Context, sourceURL, mode string) (*DumpPlan, error) {
	if IsHistoryDumpURL(sourceURL) {
		return nil, fmt.Errorf("refusing full-history dump %q: only latest-revision dumps are permitted", sourceURL)
	}

	u, err := url.Parse(sourceURL)
	if err != nil {
		return nil, fmt.Errorf("invalid source URL %q: %w", sourceURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("URL scheme must be http or https: %q", sourceURL)
	}

	// Direct file URL.
	if !strings.HasSuffix(u.Path, "/") && looksLikeDumpFile(path.Base(u.Path)) {
		date := ExtractDateFromStrings(u.Path)
		if date == "" {
			date = time.Now().UTC().Format("20060102")
		}
		return &DumpPlan{
			URLs:       []string{sourceURL},
			Date:       date,
			WikiPrefix: extractWikiPrefix(path.Base(u.Path)),
			Mode:       mode,
		}, nil
	}

	dirURL := sourceURL
	if !strings.HasSuffix(dirURL, "/") {
		dirURL += "/"
	}

	links, err := c.fetchDirLinks(ctx, dirURL)
	if err != nil {
		return nil, err
	}

	preferEnwiki := strings.HasPrefix(sourceURL, DefaultPageTitlesURL)
	directFiles := filterDumpFiles(links, mode, preferEnwiki)
	if len(directFiles) > 0 {
		date := ExtractDateFromStrings(dirURL)
		return buildDumpPlan(dirURL, directFiles, date, mode)
	}

	// Walk YYYYMMDD/ date directories from newest to oldest so an in-progress dump directory
	// that does not yet contain completed pages-articles files is skipped cleanly.
	var dateDirs []string
	for _, link := range links {
		clean := strings.TrimPrefix(link, "./")
		if m := dateDirRe.FindStringSubmatch(clean); m != nil {
			dateDirs = append(dateDirs, m[1])
		}
	}
	if len(dateDirs) == 0 {
		return nil, fmt.Errorf("no matching %s dump files found at %s", mode, dirURL)
	}
	sort.Strings(dateDirs)
	for i := len(dateDirs) - 1; i >= 0; i-- {
		candDate := dateDirs[i]
		subURL, err := resolveRelativeURL(dirURL, candDate+"/")
		if err != nil {
			return nil, err
		}
		subLinks, err := c.fetchDirLinks(ctx, subURL)
		if err != nil {
			return nil, err
		}
		subFiles := filterDumpFiles(subLinks, mode, preferEnwiki)
		if len(subFiles) > 0 {
			return buildDumpPlan(subURL, subFiles, candDate, mode)
		}
	}
	return nil, fmt.Errorf("no completed %s dump files found under %s", mode, dirURL)
}

func (c *WikimediaClient) fetchDirLinks(ctx context.Context, dirURL string) ([]string, error) {
	var body []byte
	err := c.doSerialized(ctx, dirURL, func(resp *http.Response) error {
		var rErr error
		body, rErr = io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		return rErr
	})
	if err != nil {
		return nil, fmt.Errorf("failed to fetch index %s: %w", dirURL, err)
	}

	matches := hrefRe.FindAllStringSubmatch(string(body), -1)
	links := make([]string, 0, len(matches))
	for _, m := range matches {
		href := strings.TrimSpace(m[1])
		if href == "" || href == "../" || strings.HasPrefix(href, "?") || strings.HasPrefix(href, "#") {
			continue
		}
		links = append(links, href)
	}
	return links, nil
}

type numberedShard struct {
	num  int
	link string
}

// filterDumpFiles selects one cohesive, non-overlapping set of dump files from an HTML directory index.
// In full mode it prefers numbered pages-articles shards (sorted numerically) over monolithic dumps
// so disk usage stays bounded and never downloads both sharded and monolithic copies.
func filterDumpFiles(links []string, mode string, preferEnwiki bool) []string {
	var (
		enwikiTitles     []string
		anyTitles        []string
		articleShards    []numberedShard
		multiShards      []numberedShard
		articleSingles   []string
		multiSingles     []string
		seen             = make(map[string]bool)
	)

	for _, link := range links {
		base := path.Base(strings.TrimSuffix(link, "/"))
		if base == "" || strings.HasSuffix(link, "/") || seen[base] {
			continue
		}
		seen[base] = true
		if IsHistoryDumpURL(base) || isAuxiliaryFile(base) {
			continue
		}
		if strings.Contains(strings.ToLower(base), "multistream-index") {
			continue
		}

		if m := articlesShardRe.FindStringSubmatch(base); m != nil {
			n, _ := strconv.Atoi(m[2])
			articleShards = append(articleShards, numberedShard{num: n, link: link})
			continue
		}
		if m := articlesMultiShardRe.FindStringSubmatch(base); m != nil {
			n, _ := strconv.Atoi(m[2])
			multiShards = append(multiShards, numberedShard{num: n, link: link})
			continue
		}
		if articlesSingleRe.MatchString(base) {
			articleSingles = append(articleSingles, link)
			continue
		}
		if articlesMultiSingleRe.MatchString(base) {
			multiSingles = append(multiSingles, link)
			continue
		}
		if enwikiPageTitleRe.MatchString(base) {
			enwikiTitles = append(enwikiTitles, link)
		} else if anyPageTitleRe.MatchString(base) {
			anyTitles = append(anyTitles, link)
		}
	}

	sortShards := func(shards []numberedShard) []string {
		sort.Slice(shards, func(i, j int) bool {
			if shards[i].num != shards[j].num {
				return shards[i].num < shards[j].num
			}
			return shards[i].link < shards[j].link
		})
		out := make([]string, len(shards))
		for i, s := range shards {
			out[i] = s.link
		}
		return out
	}

	if mode == modeTitles {
		if len(enwikiTitles) > 0 {
			sort.Strings(enwikiTitles)
			return enwikiTitles
		}
		if !preferEnwiki && len(anyTitles) > 0 {
			sort.Strings(anyTitles)
			return anyTitles
		}
		if len(articleShards) > 0 {
			return sortShards(articleShards)
		}
		if len(articleSingles) > 0 {
			sort.Strings(articleSingles)
			return articleSingles
		}
		return nil
	}

	// Full / corpus mode: choose one complete set of latest-revision article XML dumps.
	if len(articleShards) > 0 {
		return sortShards(articleShards)
	}
	if len(multiShards) > 0 {
		return sortShards(multiShards)
	}
	if len(articleSingles) > 0 {
		sort.Strings(articleSingles)
		return articleSingles[:1]
	}
	if len(multiSingles) > 0 {
		sort.Strings(multiSingles)
		return multiSingles[:1]
	}
	return nil
}

func buildDumpPlan(baseURL string, files []string, fallbackDate, mode string) (*DumpPlan, error) {
	urls := make([]string, 0, len(files))
	date := fallbackDate
	prefix := ""
	for _, f := range files {
		resolved, err := resolveRelativeURL(baseURL, f)
		if err != nil {
			return nil, err
		}
		urls = append(urls, resolved)
		if date == "" {
			date = ExtractDateFromStrings(path.Base(resolved))
		}
		if prefix == "" {
			prefix = extractWikiPrefix(path.Base(resolved))
		}
	}
	if date == "" {
		date = time.Now().UTC().Format("20060102")
	}
	if prefix == "" {
		prefix = "wikipedia"
	}
	return &DumpPlan{
		URLs:       urls,
		Date:       date,
		WikiPrefix: prefix,
		Mode:       mode,
	}, nil
}

func resolveRelativeURL(baseStr, refStr string) (string, error) {
	base, err := url.Parse(baseStr)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(refStr)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

func isAuxiliaryFile(name string) bool {
	lower := strings.ToLower(name)
	for _, ext := range []string{".md5", ".sha1", ".sha256", ".txt", ".html", ".json", ".rss", ".torrent", ".sig"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func looksLikeDumpFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".gz") ||
		strings.HasSuffix(lower, ".bz2") ||
		strings.HasSuffix(lower, ".xml") ||
		strings.Contains(lower, "all-titles-in-ns")
}

// ExtractDateFromStrings returns the first 8-digit YYYYMMDD date found in the inputs.
func ExtractDateFromStrings(inputs ...string) string {
	for _, s := range inputs {
		if m := dateInNameRe.FindStringSubmatch(s); m != nil {
			return m[1]
		}
	}
	return ""
}

func extractWikiPrefix(name string) string {
	if m := wikiPrefixRe.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return "wikipedia"
}

// ConfirmDownload displays the download plan and requires explicit 'y' or 'yes' confirmation.
func ConfirmDownload(r *bufio.Reader, out io.Writer, plan *DumpPlan, outputPath string) (bool, error) {
	fmt.Fprintln(out, "\nDownload plan (strictly 1 file downloaded at a time):")
	fmt.Fprintf(out, "  Mode:        %s\n", plan.Mode)
	fmt.Fprintf(out, "  Dump date:   %s\n", plan.Date)
	fmt.Fprintf(out, "  Output file: %s\n", outputPath)
	fmt.Fprintf(out, "  Files (%d):\n", len(plan.URLs))
	for _, u := range plan.URLs {
		fmt.Fprintf(out, "    - %s\n", u)
	}
	fmt.Fprint(out, "Proceed with download? [y/N]: ")

	line, err := r.ReadString('\n')
	if err != nil && len(line) == 0 {
		return false, err
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes", nil
}

// DownloadFile downloads rawURL strictly sequentially into destPath via a temporary .part file.
func (c *WikimediaClient) DownloadFile(ctx context.Context, rawURL, destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	partPath := destPath + ".part"
	err := c.doSerialized(ctx, rawURL, func(resp *http.Response) error {
		f, err := os.Create(partPath)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(f, resp.Body)
		closeErr := f.Close()
		if copyErr != nil {
			_ = os.Remove(partPath)
			return fmt.Errorf("download failed for %s: %w", rawURL, copyErr)
		}
		if closeErr != nil {
			_ = os.Remove(partPath)
			return fmt.Errorf("failed closing %s: %w", partPath, closeErr)
		}
		if err := os.Rename(partPath, destPath); err != nil {
			_ = os.Remove(partPath)
			return err
		}
		return nil
	})
	if err != nil {
		_ = os.Remove(partPath)
	}
	return err
}
