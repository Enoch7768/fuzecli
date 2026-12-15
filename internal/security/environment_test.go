package security

import (
	"reflect"
	"testing"
)

func TestSubprocessEnvironmentStripsCredentialsAndAuthPointers(t *testing.T) {
	input := []string{
		"PATH=/usr/bin",
		"HOME=/home/user",
		"APP_ENV=test",
		"XDG_SESSION_TYPE=wayland",
		"OPENAI_API_KEY=secret",
		"FUZECLI_API_TOKEN=secret",
		"AWS_SECRET_ACCESS_KEY=secret",
		"GITHUB_TOKEN=secret",
		"DB_PASSWORD=secret",
		"GOOGLE_APPLICATION_CREDENTIALS=/tmp/service-account.json",
		"SSH_AUTH_SOCK=/tmp/agent.sock",
		"NPM_CONFIG_USERCONFIG=/home/user/.npmrc",
		"PIP_CONFIG_FILE=/home/user/pip.conf",
		"DOCKER_CONFIG=/home/user/.docker",
		"KUBECONFIG=/home/user/.kube/config",
		"GIT_ASKPASS=/tmp/git-askpass",
	}
	want := []string{"PATH=/usr/bin", "HOME=/home/user", "APP_ENV=test", "XDG_SESSION_TYPE=wayland"}
	if got := SubprocessEnvironment(input); !reflect.DeepEqual(got, want) {
		t.Fatalf("SubprocessEnvironment() = %#v, want %#v", got, want)
	}
}

func TestSubprocessEnvironmentHandlesEmptyAndMalformedEntries(t *testing.T) {
	if got := SubprocessEnvironment(nil); len(got) != 0 {
		t.Fatalf("empty environment = %#v, want empty", got)
	}
	input := []string{"NO_EQUALS", "=empty-key", " PATH =/usr/bin"}
	want := []string{" PATH =/usr/bin"}
	if got := SubprocessEnvironment(input); !reflect.DeepEqual(got, want) {
		t.Fatalf("SubprocessEnvironment() = %#v, want %#v", got, want)
	}
}
