package server

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ValidateMCPAllowedHosts validates configuration syntax before it reaches
// mcp-go. Request Host matching remains implemented by the SDK.
func ValidateMCPAllowedHosts(hosts []string) error {
	for i, entry := range hosts {
		if err := validateMCPAllowedHost(entry); err != nil {
			return fmt.Errorf("mcp.allowed_hosts[%d] %q: %w", i, entry, err)
		}
	}
	return nil
}

func validateMCPAllowedHost(entry string) error {
	if entry == "" || strings.TrimSpace(entry) != entry {
		return fmt.Errorf("must be a non-empty host without surrounding whitespace")
	}
	if strings.ContainsAny(entry, "*/\\?#@") || strings.Contains(entry, "://") {
		return fmt.Errorf("wildcards, schemes, paths, queries, fragments, and userinfo are not allowed")
	}

	host, port := entry, ""
	bracketedHost := false
	if strings.HasPrefix(entry, "[") {
		bracketedHost = true
		if strings.HasSuffix(entry, "]") {
			host = strings.TrimSuffix(strings.TrimPrefix(entry, "["), "]")
		} else {
			parsedHost, parsedPort, err := net.SplitHostPort(entry)
			if err != nil || parsedPort == "" {
				return fmt.Errorf("must be a valid hostname or IP literal, optionally followed by a port")
			}
			host, port = parsedHost, parsedPort
		}
	} else if strings.Count(entry, ":") == 1 {
		parsedHost, parsedPort, err := net.SplitHostPort(entry)
		if err != nil || parsedPort == "" {
			return fmt.Errorf("port must be numeric and the authority must be valid")
		}
		host, port = parsedHost, parsedPort
	} else if strings.Count(entry, ":") > 1 && net.ParseIP(entry) == nil {
		return fmt.Errorf("unbracketed IPv6 value is invalid")
	}

	if ip := net.ParseIP(host); ip == nil {
		if bracketedHost {
			return fmt.Errorf("brackets are only valid around IPv6 literals")
		}
		if err := validateDNSHost(host); err != nil {
			return err
		}
	}
	if port != "" {
		value, err := strconv.Atoi(port)
		if err != nil || value < 1 || value > 65535 {
			return fmt.Errorf("port must be between 1 and 65535")
		}
	}
	if entry == "*" {
		return fmt.Errorf("wildcard hosts are not allowed")
	}
	if _, err := url.Parse("//" + entry); err != nil {
		return fmt.Errorf("invalid host authority: %w", err)
	}
	return nil
}

func validateDNSHost(host string) error {
	if host == "" || len(host) > 254 {
		return fmt.Errorf("hostname is empty or too long")
	}
	name := strings.TrimSuffix(host, ".")
	if name == "" {
		return fmt.Errorf("hostname is invalid")
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("hostname contains an invalid DNS label")
		}
		for _, char := range label {
			if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-') {
				return fmt.Errorf("hostname contains an invalid character")
			}
		}
	}
	return nil
}
