/*
Copyright 2026. projectsveltos.io. All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package clusterproxy

import (
	"fmt"
	"net/url"
	"strings"
	"sync"

	libsveltosv1beta1 "github.com/projectsveltos/libsveltos/api/v1beta1"
)

const (
	// wildcardHostPrefix marks an allow-list entry that matches any subdomain.
	wildcardHostPrefix = "*."
)

var (
	wiAllowedHostsMtx sync.RWMutex
	wiAllowedHosts    []string
)

// SetWorkloadIdentityAllowedHosts restricts the hosts a SveltosCluster using workload
// identity may point to. The restriction covers spec.workloadIdentity.endpoint and, for the
// OIDC provider, spec.workloadIdentity.oidc.tokenURL.
//
// Without it, whoever can create a SveltosCluster chooses the host the controller sends its
// cloud identity token (or an OIDC client secret) to. Set it whenever SveltosCluster objects
// can be created by users who must not be able to obtain the controller's credentials.
//
// Each entry is either a host name ("api.example.com"), a host and port ("api.example.com:6443"),
// or a wildcard matching any subdomain ("*.example.com"). A host name entry matches that host
// on any port. Entries are compared case-insensitively. An empty list, which is the default,
// disables the restriction.
//
// It is meant to be called once at startup, before any rest.Config is requested.
func SetWorkloadIdentityAllowedHosts(hosts []string) {
	wiAllowedHostsMtx.Lock()
	defer wiAllowedHostsMtx.Unlock()

	wiAllowedHosts = make([]string, 0, len(hosts))
	for _, host := range hosts {
		host = strings.ToLower(strings.TrimSpace(host))
		if host != "" {
			wiAllowedHosts = append(wiAllowedHosts, host)
		}
	}
}

// validateWorkloadIdentityHosts returns an error if an allow-list is configured and the
// endpoint, or the OIDC token URL, points to a host that is not in it.
func validateWorkloadIdentityHosts(wi *libsveltosv1beta1.WorkloadIdentityConfig) error {
	wiAllowedHostsMtx.RLock()
	defer wiAllowedHostsMtx.RUnlock()

	if len(wiAllowedHosts) == 0 {
		return nil
	}

	if err := validateHostAllowed("endpoint", wi.Endpoint); err != nil {
		return err
	}

	if wi.OIDC != nil {
		return validateHostAllowed("oidc.tokenURL", wi.OIDC.TokenURL)
	}

	return nil
}

// validateHostAllowed must be called with wiAllowedHostsMtx held for reading.
func validateHostAllowed(field, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("workloadIdentity.%s %q is not a valid URL with a host", field, rawURL)
	}

	if !isHostAllowed(u) {
		return fmt.Errorf("workloadIdentity.%s host %q is not in the allowed workload identity hosts",
			field, u.Host)
	}

	return nil
}

func isHostAllowed(u *url.URL) bool {
	hostname := strings.ToLower(u.Hostname())
	hostAndPort := strings.ToLower(u.Host)

	for _, allowed := range wiAllowedHosts {
		if strings.HasPrefix(allowed, wildcardHostPrefix) {
			// "*.example.com" matches "a.example.com" but not "example.com"
			if strings.HasSuffix(hostname, allowed[1:]) {
				return true
			}
			continue
		}

		if allowed == hostname || allowed == hostAndPort {
			return true
		}
	}

	return false
}
