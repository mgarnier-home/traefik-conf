package collector

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseHosts(t *testing.T) {
	got, err := ParseHosts([]string{"apollon=http://100.64.98.99:11008", " atlas = http://100.64.98.98:13000/ "})
	if err != nil {
		t.Fatal(err)
	}
	want := []Host{
		{Name: "apollon", URL: "http://100.64.98.99:11008", IP: "100.64.98.99"},
		{Name: "atlas", URL: "http://100.64.98.98:13000", IP: "100.64.98.98"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseHostsInvalid(t *testing.T) {
	for _, entries := range [][]string{
		{"apollon"},
		{"=http://1.2.3.4:1"},
		{"a="},
		{"a=1.2.3.4:1"},
		{"a=https://1.2.3.4:1"},
		{"a=http://:1"},
		{"a=http://1.2.3.4:1", "A=http://1.2.3.5:1"},
	} {
		_, err := ParseHosts(entries)
		if last := entries[len(entries)-1]; err == nil || !strings.Contains(err.Error(), last) {
			t.Errorf("%q : erreur %v, attendu une erreur qui cite %q", entries, err, last)
		}
	}
}

// validConfig est une copie du config.yml de production, clés ignorées comprises.
const validConfig = `proxies:
  - sourceIP: 100.64.98.100
    destIP: 100.64.98.97
    activated: false
hosts:
  - name: Apollon
    ip: 100.64.98.99
sablierUrl: http://100.64.98.100:12026
sablierTheme: custom
sablierSessionDuration: 1m
domainName: mgarnier11.fr
defaultEntrypoints: https
defaultMiddlewares: ip-wl@file,authelia@file
`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfig(t *testing.T) {
	got, err := loadConfig(writeConfig(t, validConfig))
	if err != nil {
		t.Fatal(err)
	}
	want := &Config{
		DomainName:             "mgarnier11.fr",
		DefaultEntrypoints:     "https",
		DefaultMiddlewares:     "ip-wl@file,authelia@file",
		SablierURL:             "http://100.64.98.100:12026",
		SablierTheme:           "custom",
		SablierSessionDuration: "1m",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	got, err := loadConfig(writeConfig(t, "domainName: d\ndefaultEntrypoints: e\ndefaultMiddlewares: m\ndefaultTls:\n  defaultCertResolver: r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.SablierTheme != "default" || got.SablierSessionDuration != "5m" {
		t.Errorf("valeurs par défaut de sablier : %q, %q", got.SablierTheme, got.SablierSessionDuration)
	}
	if got.DefaultTLS == nil || got.DefaultTLS.CertResolver != "r" {
		t.Errorf("DefaultTLS : %+v", got.DefaultTLS)
	}
}

func TestLoadConfigInvalid(t *testing.T) {
	if _, err := loadConfig(filepath.Join(t.TempDir(), "absent.yml")); err == nil {
		t.Error("fichier absent accepté")
	}
	for _, tt := range []struct{ content, inError string }{
		{"a: [", ""},
		{"", "domainName"},
		{strings.Replace(validConfig, "domainName", "domaineName", 1), "domainName"},
		{strings.Replace(validConfig, "defaultEntrypoints", "entrypoints", 1), "defaultEntrypoints"},
		{strings.Replace(validConfig, "defaultMiddlewares", "defaultMiddleware", 1), "defaultMiddlewares"},
		{strings.Replace(validConfig, "ip-wl@file,authelia@file", `","`, 1), "defaultMiddlewares"},
		{strings.Replace(validConfig, "ip-wl@file,authelia@file", `" , "`, 1), "defaultMiddlewares"},
	} {
		if _, err := loadConfig(writeConfig(t, tt.content)); err == nil || !strings.Contains(err.Error(), tt.inError) {
			t.Errorf("config %q : erreur %v, attendu une erreur qui cite %q", tt.content, err, tt.inError)
		}
	}
}
