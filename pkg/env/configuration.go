package env

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
	sshGit "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/hashload/boss/pkg/consts"
	"github.com/hashload/boss/pkg/msg"
	"github.com/hashload/boss/utils/crypto"
	"golang.org/x/crypto/ssh"
)

// Configuration represents the global configuration for Boss.
// This struct implements the ConfigProvider interface for dependency injection.
// See pkg/env/interfaces.go for interface details.
//
// The configuration is loaded once at startup and injected throughout
// the application via the ConfigProvider interface.
type Configuration struct {
	path                string           `json:"-"`
	Key                 string           `json:"id"`
	Auth                map[string]*Auth `json:"auth"`
	PurgeTime           int              `json:"purge_after"`
	InternalRefreshRate int              `json:"internal_refresh_rate"`
	LastPurge           time.Time        `json:"last_purge_cache"`
	LastInternalUpdate  time.Time        `json:"last_internal_update"`
	DelphiPath          string           `json:"delphi_path,omitempty"`
	ConfigVersion       int64            `json:"config_version"`
	GitEmbedded         bool             `json:"git_embedded"`
	GitShallow          bool             `json:"git_shallow,omitempty"`
	// Aliases maps a short project name to the repository URL it stands for,
	// so `boss install <alias>` works like `boss install <url>`.
	// An alias wins over the built-in github.com/hashload/ fallback for a
	// bare name. Managed with `boss config alias add|list|remove`.
	Aliases map[string]string `json:"aliases,omitempty"`

	Advices struct {
		SetupPath bool `json:"setup_path,omitempty"`
	} `json:"advices"`
}

// Auth represents authentication credentials for a repository.
type Auth struct {
	UseSSH     bool   `json:"use,omitempty"`
	Path       string `json:"path,omitempty"`
	User       string `json:"user,omitempty"`
	Pass       string `json:"pass,omitempty"`
	PassPhrase string `json:"keypass,omitempty"`

	// Legacy credentials written by Boss up to v3.0.12, encrypted with the old
	// AES-CFB scheme. They are kept on the struct so that saving a configuration
	// that has not been migrated yet round-trips them instead of dropping them.
	// Migration 7 consumes and clears these fields.
	LegacyUser       string `json:"x,omitempty"`
	LegacyPass       string `json:"y,omitempty"`
	LegacyPassPhrase string `json:"z,omitempty"`
}

// GetUser returns the decrypted username.
// An empty value means "not set" and is returned as-is, without decrypting.
func (a *Auth) GetUser() string {
	if a.User == "" {
		return ""
	}
	ret, err := crypto.Decrypt(crypto.MachineKey(), a.User)
	if err != nil {
		msg.Err("❌ Failed to decrypt user.")
		return ""
	}
	return ret
}

// GetPassword returns the decrypted password.
// An empty value means "not set" and is returned as-is, without decrypting.
func (a *Auth) GetPassword() string {
	if a.Pass == "" {
		return ""
	}
	ret, err := crypto.Decrypt(crypto.MachineKey(), a.Pass)
	if err != nil {
		msg.Die("❌ Failed to decrypt pass: %s\n   Run 'boss login' to store the credential again.", err)
		return ""
	}

	return ret
}

// GetPassPhrase returns the decrypted passphrase.
// An empty value means "the key has no passphrase" and is returned as-is: SSH
// keys without a passphrase legitimately have nothing stored here.
func (a *Auth) GetPassPhrase() string {
	if a.PassPhrase == "" {
		return ""
	}
	ret, err := crypto.Decrypt(crypto.MachineKey(), a.PassPhrase)
	if err != nil {
		msg.Die("❌ Failed to decrypt PassPhrase: %s\n   Run 'boss login' to store the credential again.", err)
		return ""
	}
	return ret
}

// SetUser encrypts and sets the username.
func (a *Auth) SetUser(user string) {
	if encryptedUser, err := crypto.Encrypt(crypto.MachineKey(), user); err != nil {
		msg.Die("❌ Failed to crypt user: %s", err)
	} else {
		a.User = encryptedUser
	}
}

// SetPass encrypts and sets the password.
func (a *Auth) SetPass(pass string) {
	if cPass, err := crypto.Encrypt(crypto.MachineKey(), pass); err != nil {
		msg.Die("❌ Failed to crypt pass: %s", err)
	} else {
		a.Pass = cPass
	}
}

// SetPassPhrase encrypts and sets the passphrase.
func (a *Auth) SetPassPhrase(passphrase string) {
	if cPassPhrase, err := crypto.Encrypt(crypto.MachineKey(), passphrase); err != nil {
		msg.Die("❌ Failed to crypt PassPhrase: %s", err)
	} else {
		a.PassPhrase = cPassPhrase
	}
}

// usesSSHTransport reports whether rawURL is fetched over SSH.
func usesSSHTransport(rawURL string) bool {
	switch {
	case strings.HasPrefix(rawURL, "ssh://"):
		return true
	case strings.HasPrefix(rawURL, "http://"),
		strings.HasPrefix(rawURL, "https://"),
		strings.HasPrefix(rawURL, "git://"),
		strings.HasPrefix(rawURL, "file://"):
		return false
	default:
		// scp-like syntax: [user@]host:path
		return strings.Contains(rawURL, "@")
	}
}

// ResolveAlias returns the repository URL registered for a project alias.
// The second return value reports whether the alias exists.
func (c *Configuration) ResolveAlias(name string) (string, bool) {
	if c == nil || c.Aliases == nil {
		return "", false
	}
	url, ok := c.Aliases[name]
	return url, ok
}

// GetAuthForURL returns the authentication method for a repository, but only
// when the stored credential fits the transport rawURL will use.
//
// The credential is keyed by host, while the transport comes from the URL the
// repository actually fetches from. Those two disagree whenever a cache was
// cloned over HTTPS before an SSH login was configured for that host. Handing
// an SSH credential to the HTTP transport makes go-git fail the fetch with
// "invalid auth method" -- older versions silently ignored it instead, which is
// why this only started biting after the go-git upgrade.
//
// Returning nil means "fetch anonymously", which is what go-git used to do on
// its own and is correct for the public repositories this affects. A private
// repository reached over the wrong transport still fails, as it always did.
func (c *Configuration) GetAuthForURL(repo, rawURL string) transport.AuthMethod {
	auth := c.Auth[repo]
	if auth == nil {
		return nil
	}

	if rawURL != "" && auth.UseSSH != usesSSHTransport(rawURL) {
		msg.Debug("Skipping the credential stored for %s: it does not fit the transport of %s", repo, rawURL)
		return nil
	}

	return c.GetAuth(repo)
}

// GetAuth returns the authentication method for a repository.
//
// Prefer GetAuthForURL when the URL being reached is known: this one cannot
// tell whether the credential fits the transport.
func (c *Configuration) GetAuth(repo string) transport.AuthMethod {
	auth := c.Auth[repo]

	switch {
	case auth == nil:
		return nil
	case auth.UseSSH:
		pem, err := os.ReadFile(auth.Path)
		if err != nil {
			msg.Die("❌ Failed to open ssh key %s", err)
		}
		var signer ssh.Signer

		if passPhrase := auth.GetPassPhrase(); passPhrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(passPhrase))
		} else {
			signer, err = ssh.ParsePrivateKey(pem)
		}

		if err != nil {
			msg.Die("❌ Failed to parse SSH private key: %v\n   Run 'boss login' to store the key and its passphrase again.", err)
		}
		return &sshGit.PublicKeys{User: "git", Signer: signer}

	default:
		return &http.BasicAuth{Username: auth.GetUser(), Password: auth.GetPassword()}
	}
}

// SaveConfiguration saves the configuration to disk.
func (c *Configuration) SaveConfiguration() {
	jsonString, err := json.MarshalIndent(c, "", "\t")
	if err != nil {
		msg.Die("❌ Failed to parse config file", err.Error())
	}

	err = os.MkdirAll(c.path, 0755) // #nosec G301 -- Standard permissions for Boss cache directory
	if err != nil {
		msg.Die("❌ Failed to create path", c.path, err.Error())
	}

	configPath := filepath.Join(c.path, consts.BossConfigFile)
	f, err := os.Create(configPath) // #nosec G304 -- Creating Boss configuration file in known location
	if err != nil {
		msg.Die("❌ Failed to create file ", configPath, err.Error())
		return
	}

	defer func() { _ = f.Close() }()

	_, err = f.Write(jsonString)
	if err != nil {
		msg.Die("❌ Failed to write cache file", err.Error())
	}
}

// makeDefault creates a default configuration.
func makeDefault(configPath string) *Configuration {
	return &Configuration{
		path:                configPath,
		PurgeTime:           3,
		InternalRefreshRate: 5,
		LastInternalUpdate:  time.Now(),
		Auth:                make(map[string]*Auth),
		Key:                 crypto.Md5MachineID(),
		GitEmbedded:         true,
		GitShallow:          false, // Default to full clone for compatibility
		Aliases:             make(map[string]string),
	}
}

// LoadConfiguration loads the configuration from disk.
func LoadConfiguration(cachePath string) (*Configuration, error) {
	configuration := &Configuration{
		PurgeTime: 3,
	}

	configFileName := filepath.Join(cachePath, consts.BossConfigFile)
	buffer, err := os.ReadFile(configFileName) // #nosec G304 -- Reading Boss configuration file from cache directory
	if err != nil {
		return makeDefault(cachePath), err
	}
	err = json.Unmarshal(buffer, configuration)
	if err != nil {
		msg.Err("❌ Failed to load cfg %s", err)
		return makeDefault(cachePath), err
	}
	if configuration.Key != crypto.Md5MachineID() {
		msg.Err("❌ Failed to load auth... recreate login accounts")
		configuration.Key = crypto.Md5MachineID()
		configuration.Auth = make(map[string]*Auth)
	}

	configuration.path = cachePath

	return configuration, nil
}
