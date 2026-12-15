package security

import "strings"

func SubprocessEnvironment(environment []string) []string {
	blocked := []string{
		"API_KEY", "APIKEY", "TOKEN", "SECRET", "PASSWORD", "PASSWD",
		"CREDENTIAL", "PRIVATE_KEY", "PRIVATEKEY", "BEARER", "AUTHORIZATION",
		"ACCESS_KEY", "CLIENT_SECRET", "COOKIE", "SESSION_TOKEN", "SESSION_SECRET", "SESSION_KEY", "SESSION_COOKIE", "SESSION_ID", "SESSIONID", "SSH_AUTH_SOCK",
		"SSH_AGENT_PID", "NPM_CONFIG_USERCONFIG", "PIP_CONFIG_FILE",
		"DOCKER_CONFIG", "KUBECONFIG", "GIT_ASKPASS",
	}
	clean := make([]string, 0, len(environment))
	for _, entry := range environment {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		name := strings.ToUpper(strings.TrimSpace(key))
		if name == "" {
			continue
		}
		sensitive := false
		for _, marker := range blocked {
			if strings.Contains(name, marker) {
				sensitive = true
				break
			}
		}
		if !sensitive {
			clean = append(clean, entry)
		}
	}
	return clean
}
