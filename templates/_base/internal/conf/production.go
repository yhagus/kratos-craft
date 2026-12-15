package conf

import (
	"errors"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"strings"
)

// mailpitPort is the SMTP port of the local Mailpit that development uses.
const mailpitPort = "1025"

// checkProduction rejects the development defaults of configs/config.yaml
// that are unsafe or cannot work in a deployment: plaintext database
// connections, local frontends and mail capture, and reserved example
// domains. Secrets are checked separately.
func checkProduction(cfg *Config) error {
	// Plaintext stays acceptable over loopback, where a sidecar or proxy
	// such as the Cloud SQL Auth Proxy encrypts the onward connection.
	if host, _, err := net.SplitHostPort(cfg.DbAddr); cfg.DbSslmode == "disable" && (err != nil || !loopbackHost(host)) {
		return errors.New("DB_SSLMODE must encrypt database connections in production: use require or verify-full")
	}
	if app, err := url.Parse(cfg.WebAppUrl); err != nil || reservedHost(app.Hostname()) {
		return errors.New("WEB_APP_URL must name the deployed frontend in production, not a local or example host")
	}
	for _, value := range cfg.CorsOrigins {
		if origin, err := url.Parse(value); err != nil || reservedHost(origin.Hostname()) {
			return errors.New("CORS_ORIGINS must list deployed origins in production, not local or example hosts")
		}
	}
	if host, port, err := net.SplitHostPort(cfg.SmtpAddr); err != nil || (port == mailpitPort && loopbackHost(host)) {
		return errors.New("SMTP_ADDR must name a mail server in production, not the local Mailpit")
	}
	if reservedMail(cfg.MailFrom) {
		return errors.New("MAIL_FROM must use a domain you send from in production, not an example domain")
	}
	if cfg.SeedAdminEmail != "" && reservedMail(cfg.SeedAdminEmail) {
		return errors.New("SEED_ADMIN_EMAIL must be a deliverable address in production, not an example domain")
	}
	return nil
}

// reservedMail reports whether address is unparseable or at a reserved host.
func reservedMail(address string) bool {
	addr, err := mail.ParseAddress(address)
	if err != nil {
		return true
	}
	_, domain, _ := strings.Cut(addr.Address, "@")
	return reservedHost(domain)
}

// loopbackHost reports whether host names this machine.
func loopbackHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback()
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// reservedHost reports whether host is a loopback or unspecified address, or
// a name reserved for local use, testing or documentation (RFC 2606, 6761),
// none of which a deployment can serve or receive mail at.
func reservedHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	if host == "" {
		return true
	}
	for _, name := range []string{"localhost", "test", "example", "invalid", "example.com", "example.net", "example.org"} {
		if host == name || strings.HasSuffix(host, "."+name) {
			return true
		}
	}
	return false
}
