package ovh

import (
	"os"
	"path/filepath"
	"testing"
)

func writeOvhConf(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "ovh.conf")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestApplyProfileFromConfigFileEnv(t *testing.T) {
	for _, env := range []string{"OVH_ENDPOINT", "OVH_APPLICATION_KEY", "OVH_APPLICATION_SECRET", "OVH_CONSUMER_KEY"} {
		t.Setenv(env, "")
	}

	// A profile of the same name in a default location must be ignored
	defaultPath := writeOvhConf(t, "[profile:test]\nconsumer_key=default\n")
	old := ovhConfPaths
	ovhConfPaths = []string{defaultPath}
	t.Cleanup(func() { ovhConfPaths = old })

	t.Setenv("OVH_CONFIG_FILE", writeOvhConf(t, `[profile:test]
endpoint=ovh-eu
application_key=key
application_secret=secret
consumer_key=consumer
`))

	c := Config{Profile: "test"}
	if err := c.applyProfile(); err != nil {
		t.Fatal(err)
	}

	if c.Endpoint != "ovh-eu" || c.ApplicationKey != "key" || c.ApplicationSecret != "secret" || c.ConsumerKey != "consumer" {
		t.Fatalf("unexpected configuration: %+v", c)
	}
}

func TestApplyProfileFromMissingConfigFileEnv(t *testing.T) {
	defaultPath := writeOvhConf(t, "[profile:test]\nconsumer_key=default\n")
	old := ovhConfPaths
	ovhConfPaths = []string{defaultPath}
	t.Cleanup(func() { ovhConfPaths = old })

	t.Setenv("OVH_CONFIG_FILE", filepath.Join(t.TempDir(), "missing.conf"))

	c := Config{Profile: "test"}
	err := c.applyProfile()
	if err == nil || err.Error() != `profile "test" not found in OVH configuration files` {
		t.Fatalf("unexpected error: %v", err)
	}
}
