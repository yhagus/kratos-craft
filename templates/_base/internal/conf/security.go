package conf

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// loadSecurity reads the browser and throttling settings into cfg.
func loadSecurity(cfg *Config, lookup func(string) string) error {
	for _, value := range strings.Split(lookup("CORS_ORIGINS"), ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		origin, err := url.Parse(value)
		if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" || origin.User != nil || strings.TrimSuffix(origin.Path, "/") != "" || origin.RawQuery != "" || origin.Fragment != "" {
			return errors.New("CORS_ORIGINS must be a comma-separated list of http or https origins")
		}
		cfg.CorsOrigins = append(cfg.CorsOrigins, origin.Scheme+"://"+origin.Host)
	}
	var err error
	cfg.TrustProxy, err = strconv.ParseBool(lookup("TRUST_PROXY"))
	if err != nil {
		return errors.New("TRUST_PROXY must be true or false")
	}
	cfg.Throttle = &Throttle{}
	count, err := strconv.ParseInt(lookup("THROTTLE_LIMIT"), 10, 32)
	if err != nil || count < 1 {
		return errors.New("THROTTLE_LIMIT must be a positive integer")
	}
	window, err := parseSeconds(lookup("THROTTLE_TTL"))
	if err != nil {
		return errors.New("THROTTLE_TTL must be a positive whole-second duration")
	}
	cfg.Throttle.Global = &Limit{Count: int32(count), WindowSeconds: window}
	for key, target := range map[string]**Limit{
		"AUTH_THROTTLE_REGISTER": &cfg.Throttle.Register,
		"AUTH_THROTTLE_LOGIN":    &cfg.Throttle.Login,
		"AUTH_THROTTLE_MAIL":     &cfg.Throttle.Mail,
		"AUTH_THROTTLE_RESET":    &cfg.Throttle.PasswordReset,
	} {
		if *target, err = parseLimit(lookup(key)); err != nil {
			return fmt.Errorf("%s must be <limit>/<duration>, for example 10/1m", key)
		}
	}
	return nil
}

// parseLimit reads a limit written as <count>/<duration>, such as 3/15m.
func parseLimit(value string) (*Limit, error) {
	countText, windowText, ok := strings.Cut(value, "/")
	if !ok {
		return nil, errors.New("missing window")
	}
	count, err := strconv.ParseInt(countText, 10, 32)
	if err != nil || count < 1 {
		return nil, errors.New("invalid count")
	}
	window, err := parseSeconds(windowText)
	if err != nil {
		return nil, err
	}
	return &Limit{Count: int32(count), WindowSeconds: window}, nil
}
