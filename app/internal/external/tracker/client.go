package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	http   *http.Client
	config credentials
}

type credentials struct {
	GitHubToken string `json:"githubToken"`
	JiraSite    string `json:"jiraSite"`
	JiraEmail   string `json:"jiraEmail"`
	JiraToken   string `json:"jiraToken"`
}

var (
	githubRef = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100})#([1-9][0-9]{0,14})$`)
	jiraRef   = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,49}-[1-9][0-9]{0,14}$`)
	jiraSite  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,61}[a-z0-9]?\.atlassian\.net$`)
)

func Open() (*Client, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, errors.New("cannot locate your home directory")
	}
	var config credentials
	path := filepath.Join(home, ".config", "antra", "trackers.json")
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 16384 {
			return nil, errors.New("use a private regular ~/.config/antra/trackers.json file (chmod 600)")
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil || json.Unmarshal(data, &config) != nil {
			return nil, errors.New("cannot read ~/.config/antra/trackers.json as JSON")
		}
	} else if !os.IsNotExist(err) {
		return nil, errors.New("cannot access ~/.config/antra/trackers.json")
	}
	return &Client{
		config: config,
		http: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (c *Client) endpoint(provider, ref string) (string, error) {
	switch provider {
	case "GitHub":
		parts := githubRef.FindStringSubmatch(ref)
		if len(parts) == 3 && !strings.HasSuffix(parts[1], "/.") && !strings.HasSuffix(parts[1], "/..") {
			return "https://api.github.com/repos/" + parts[1] + "/issues/" + parts[2], nil
		}
		return "", errors.New("enter owner/repository#123")
	case "Jira":
		if !jiraRef.MatchString(ref) {
			return "", errors.New("enter a Jira key such as ENG-123")
		}
		if !jiraSite.MatchString(c.config.JiraSite) || c.config.JiraEmail == "" || c.config.JiraToken == "" {
			return "", errors.New("configure jiraSite, jiraEmail and jiraToken in ~/.config/antra/trackers.json")
		}
		return "https://" + c.config.JiraSite + "/rest/api/3/issue/" + ref, nil
	default:
		return "", errors.New("unsupported tracker")
	}
}

func (c *Client) send(ctx context.Context, method, endpoint string, payload any) ([]byte, error) {
	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			return nil, errors.New("invalid tracker payload")
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, &body)
	if err != nil {
		return nil, errors.New("invalid tracker URL")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if req.URL.Host == "api.github.com" {
		if c.config.GitHubToken != "" {
			req.Header.Set("Authorization", "Bearer "+c.config.GitHubToken)
		} else if method != http.MethodGet {
			return nil, errors.New("configure githubToken in ~/.config/antra/trackers.json to publish")
		}
	} else {
		req.SetBasicAuth(c.config.JiraEmail, c.config.JiraToken)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("tracker unavailable or timed out, refresh before retrying")
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case 200, 201, 204:
		const limit = 2 << 20
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || len(data) > limit {
			return nil, errors.New("incomplete tracker response or response exceeds 2 MiB")
		}
		return data, nil
	case 401:
		return nil, errors.New("authentication failed, check the API token")
	case 403, 429:
		if resp.StatusCode == 429 || resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return nil, errors.New("rate limit reached, wait before refreshing")
		}
		return nil, errors.New("access denied, check project and issue permissions")
	case 404, 410:
		return nil, errors.New("issue missing, moved or inaccessible")
	case 409, 412:
		return nil, errors.New("remote issue changed, refresh before retrying")
	case 400, 422:
		return nil, errors.New("tracker rejected a field or transition, check the issue workflow")
	default:
		return nil, fmt.Errorf("tracker returned HTTP %d, check the issue before retrying", resp.StatusCode)
	}
}
