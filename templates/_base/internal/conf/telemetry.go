package conf

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// minMetricsToken keeps scrape credentials out of guessing range.
const minMetricsToken = 24

// loadTelemetry reads the trace export and metrics exposure settings into cfg.
func loadTelemetry(cfg *Config, lookup func(string) string) error {
	if value := strings.TrimSpace(lookup("OTEL_EXPORTER_OTLP_ENDPOINT")); value != "" {
		endpoint, err := url.Parse(value)
		if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return errors.New("OTEL_EXPORTER_OTLP_ENDPOINT must be an http or https URL such as http://127.0.0.1:4318")
		}
		cfg.OtlpEndpoint = strings.TrimSuffix(endpoint.String(), "/")
	}
	var err error
	cfg.MetricsEnabled, err = strconv.ParseBool(lookup("METRICS_ENABLED"))
	if err != nil {
		return errors.New("METRICS_ENABLED must be true or false")
	}
	cfg.MetricsToken = lookup("METRICS_TOKEN")
	if cfg.MetricsToken != "" && (utf8.RuneCountInString(cfg.MetricsToken) < minMetricsToken || placeholder(cfg.MetricsToken)) {
		return errors.New("METRICS_TOKEN requires at least 24 random characters")
	}
	for _, value := range strings.Split(lookup("METRICS_ALLOWED_NETWORKS"), ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return errors.New("METRICS_ALLOWED_NETWORKS must be a comma-separated list of CIDR prefixes")
		}
		cfg.MetricsAllowedNetworks = append(cfg.MetricsAllowedNetworks, prefix.Masked().String())
	}
	return nil
}
