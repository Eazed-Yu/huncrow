package gitx

import (
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// HostKind identifies a hosting provider's URL format. Values are safe to share.
type HostKind int

const (
	HostUnknown HostKind = iota
	HostGitHub
	HostGitLab
	HostBitbucket
	HostGitee
	HostAzure
	HostGitea
)

// Hosting is a remote's web location. Values are safe to share.
type Hosting struct {
	Kind HostKind
	Base string // Repository web URL, for example "https://github.com/owner/repo".
}

// ParseHosting maps HTTP(S), SSH and SCP-style Git remotes to web URLs.
// Known hosts take precedence over hint. Unknown hosts still have a Base.
func ParseHosting(remoteURL string, hint HostKind) (Hosting, bool) {
	remote, ok := parseHostingRemote(strings.TrimSpace(remoteURL))
	if !ok || !validHostingHost(remote) {
		return Hosting{}, false
	}
	repoPath := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(remote.Path, "/"), "/"), ".git")
	if !validHostingPath(repoPath) || encodedHostingSlash(remote) {
		return Hosting{}, false
	}
	if remote.Scheme == "ssh" {
		if repoPath, ok = hostingSSHLocation(remote, repoPath); !ok {
			return Hosting{}, false
		}
	}
	kind := hostingKind(remote.Hostname())
	if !validHostingRepo(kind, repoPath) {
		return Hosting{}, false
	}
	if kind == HostUnknown && hint > HostUnknown && hint <= HostGitea {
		kind = hint
	}
	base := &url.URL{
		Scheme:  remote.Scheme,
		Host:    strings.ToLower(remote.Host),
		Path:    "/" + repoPath,
		RawPath: "/" + escapeHostingPath(repoPath),
	}
	return Hosting{Kind: kind, Base: base.String()}, true
}

func parseHostingRemote(remote string) (*url.URL, bool) {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		return u, err == nil && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "ssh")
	}
	// SCP syntax separates the authority and path with a colon outside IPv6 brackets.
	start := 0
	if end := strings.IndexByte(remote, ']'); end >= 0 && strings.Contains(remote[:end], "[") {
		start = end + 1
	}
	index := strings.IndexByte(remote[start:], ':')
	if index < 0 {
		return nil, false
	}
	index += start
	authority, repoPath := remote[:index], remote[index+1:]
	if strings.ContainsAny(authority, "/\\?#") || len(authority) == 1 {
		return nil, false // Includes Windows drive-relative and drive-absolute paths.
	}
	u, err := url.Parse("ssh://" + authority)
	if err != nil {
		return nil, false
	}
	u.Path = "/" + strings.TrimPrefix(repoPath, "/")
	return u, true
}

func hostingSSHLocation(remote *url.URL, repoPath string) (string, bool) {
	host := strings.ToLower(remote.Hostname())
	remote.Scheme = "https"
	switch host {
	case "ssh.dev.azure.com":
		parts := strings.Split(repoPath, "/")
		if len(parts) != 4 || parts[0] != "v3" {
			return "", false
		}
		remote.Host = "dev.azure.com"
		return parts[1] + "/" + parts[2] + "/_git/" + parts[3], true
	case "ssh.github.com":
		remote.Host = "github.com"
	default:
		// SSH ingress ports on public providers do not select a web port.
		if remote.Port() != "" && (remote.Port() == "22" || hostingKind(host) != HostUnknown) {
			remote.Host = host
			if strings.Contains(host, ":") {
				remote.Host = "[" + host + "]"
			}
		}
	}
	return repoPath, true
}

func hostingKind(host string) HostKind {
	switch strings.ToLower(host) {
	case "github.com":
		return HostGitHub
	case "gitlab.com":
		return HostGitLab
	case "bitbucket.org":
		return HostBitbucket
	case "gitee.com":
		return HostGitee
	case "dev.azure.com":
		return HostAzure
	case "gitea.com", "codeberg.org", "code.forgejo.org":
		return HostGitea
	default:
		return HostUnknown
	}
}

func validHostingRepo(kind HostKind, repoPath string) bool {
	parts := strings.Split(repoPath, "/")
	switch kind {
	case HostAzure:
		return len(parts) == 4 && parts[2] == "_git"
	case HostGitLab:
		return len(parts) >= 2 && !strings.Contains("/"+repoPath+"/", "/-/")
	case HostUnknown:
		return true
	default:
		return len(parts) == 2
	}
}

var hostingHostname = regexp.MustCompile(`^[\p{L}\p{N}_-]+(?:\.[\p{L}\p{N}_-]+)*\.?$`)

func validHostingHost(u *url.URL) bool {
	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return false
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return false
	}
	host := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.Is6() && ip.Zone() == ""
	}
	return hostingHostname.MatchString(host)
}

func encodedHostingSlash(u *url.URL) bool {
	return strings.Contains(strings.ToLower(u.EscapedPath()), "%2f")
}

func validHostingPath(path string) bool {
	if strings.ContainsRune(path, '\\') || strings.ContainsFunc(path, func(r rune) bool { return r < 32 || r == 127 }) {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func escapeHostingPath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
