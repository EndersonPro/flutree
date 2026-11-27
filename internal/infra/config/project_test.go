package config

import (
	"strings"
	"testing"
)

func TestParseProjectConfigReadsEveryKey(t *testing.T) {
	cfg, err := parseProjectConfig("/r/.flutree.yaml", []byte(`version: 1
packages: [core, ../ui]
base_branch: develop
package_base: {core: main}
sdk: {manager: FVM}
sync: {update_local_base: always}
branch_template: "task/{name}"
copy_root_files: [".env.local"]
link_remote: {provider: github}
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Packages) != 2 || cfg.BaseBranch != "develop" || cfg.PackageBase["core"] != "main" ||
		cfg.SDKManager != "fvm" || cfg.UpdateLocalBase != "always" || cfg.BranchTemplate != "task/{name}" ||
		len(cfg.CopyRootFiles) != 1 || !cfg.HasLinkRemote || len(cfg.Warnings) != 0 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestParseProjectConfigUnknownKeysWarn(t *testing.T) {
	cfg, err := parseProjectConfig("/r/.flutree.yaml", []byte("nope: 1\nsdk:\n  other: x\n"))
	if err != nil || len(cfg.Warnings) != 2 {
		t.Fatalf("cfg=%+v err=%v, want two warnings", cfg, err)
	}
}

func TestParseProjectConfigEmptyFileIsValid(t *testing.T) {
	for _, content := range []string{"", "# only a comment\n", "---\n"} {
		if cfg, err := parseProjectConfig("/r/.flutree.yaml", []byte(content)); err != nil || cfg == nil {
			t.Fatalf("%q: cfg=%v err=%v", content, cfg, err)
		}
	}
}

func TestParseProjectConfigInvalidValuesNameFileAndKey(t *testing.T) {
	for key, content := range map[string]string{
		"sdk.manager":            "sdk: {manager: x}",
		"sync.update_local_base": "sync: {update_local_base: x}",
		"branch_template":        "branch_template: nope",
		"packages":               "packages: [1, 2]",
		"package_base":           "package_base: [a]",
		"link_remote":            "link_remote: 3",
		"version":                "version: 9",
	} {
		_, err := parseProjectConfig("/r/.flutree.yaml", []byte(content))
		if err == nil || !strings.Contains(err.Error(), "'"+key+"'") || !strings.Contains(err.Error(), "/r/.flutree.yaml") {
			t.Errorf("%s: err = %v, want it to name the key and the file", key, err)
		}
	}
}
