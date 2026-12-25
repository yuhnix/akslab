package azure

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const group = "/subscriptions/" + sub + "/resourceGroups/rg"

func TestReadListFollowsPages(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		if v := r.URL.Query()["api-version"]; !slices.Equal(v, []string{apiNetwork}) {
			t.Errorf("api-version %v", v)
		}
		if r.URL.Query().Get("$skiptoken") == "" {
			reply(w, 200, `{"value":[{"name":"a"}],"nextLink":"https://`+r.Host+r.URL.Path+`?api-version=`+apiNetwork+`&$skiptoken=x"}`)
			return
		}
		reply(w, 200, `{"value":[{"name":"b"}]}`)
	})
	all, err := Peerings(context.Background(), c, group+"/providers/Microsoft.Network/virtualNetworks/v")
	if err != nil || len(all) != 2 || all[1].Name != "b" {
		t.Fatalf("%+v %v", all, err)
	}
}

func TestPurgeVault(t *testing.T) {
	const name = "kv-x"
	for label, tc := range map[string]struct {
		status  int
		owner   string
		purged  bool
		refused bool
	}{
		"own vault":     {200, group, true, false},
		"other casing":  {200, strings.ToUpper(group), true, false},
		"absent":        {404, "", false, false},
		"foreign vault": {200, group + "-other", false, true},
		"unreadable":    {403, "", false, true},
	} {
		t.Run(label, func(t *testing.T) {
			purged := false
			c := client(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					purged = strings.HasSuffix(r.URL.Path, "/locations/westeurope/deletedVaults/"+name+"/purge")
					w.WriteHeader(200)
					return
				}
				reply(w, tc.status, `{"properties":{"vaultId":"`+tc.owner+`/providers/Microsoft.KeyVault/vaults/`+name+`"},"error":{"code":"X"}}`)
			})
			err := c.PurgeVault(context.Background(), "westeurope", name, group)
			if purged != tc.purged || (err != nil) != tc.refused {
				t.Errorf("purged %v, error %v", purged, err)
			}
		})
	}
}

func TestProbeAPI(t *testing.T) {
	output, script := "", ""
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Script []string }
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		script = strings.Join(body.Script, "\n")
		answer, _ := json.Marshal(map[string]any{"value": []any{map[string]any{"message": output}}})
		reply(w, 200, string(answer))
	})
	vm := group + "/providers/Microsoft.Compute/virtualMachines/m"
	for text, want := range map[string]bool{
		"akslab-probe address=10.20.0.4 status=401": true,
		"akslab-probe address=10.20.0.4 status=000": false,
		"akslab-probe address=20.1.2.3 status=401":  false,
		"akslab-probe address= status=000":          false,
	} {
		output = "Enable succeeded: \n[stdout]\n" + text + "\n\n[stderr]\n"
		p, err := ProbeAPI(context.Background(), c, vm, "a.privatelink.westeurope.azmk8s.io")
		if err != nil || p.Reached() != want {
			t.Errorf("%q: %+v %v", text, p, err)
		}
	}
	if !strings.Contains(script, "h=a.privatelink.westeurope.azmk8s.io") {
		t.Errorf("script %q", script)
	}
	output = "nothing"
	if _, err := ProbeAPI(context.Background(), c, vm, "a.b"); err == nil {
		t.Error("missing probe result accepted")
	}
	script = ""
	if _, err := ProbeAPI(context.Background(), c, vm, "a;reboot"); err == nil || script != "" {
		t.Error("an unsafe host name reached the VM")
	}
}

func TestKubernetesVersion(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(w, 200, `{"values":[
			{"version":"1.36","isPreview":true,"patchVersions":{"1.36.0":{}}},
			{"version":"1.35","isDefault":true,"capabilities":{"supportPlan":["KubernetesOfficial"]},"patchVersions":{"1.35.4":{}}},
			{"version":"1.34","capabilities":{"supportPlan":["KubernetesOfficial"]},"patchVersions":{"1.34.8":{}}},
			{"version":"1.30","capabilities":{"supportPlan":["AKSLongTermSupport"]},"patchVersions":{"1.30.9":{}}}]}`)
	})
	for previous, want := range map[bool]int{false: 35, true: 34} {
		v, err := c.KubernetesVersion(context.Background(), "westeurope", previous)
		if err != nil || Minor(v) != want {
			t.Errorf("previous %v: %q %v", previous, v, err)
		}
	}
	for v, want := range map[string]int{"1.35": 35, "1.35.4": 35, "": -1, "x": -1} {
		if Minor(v) != want {
			t.Errorf("Minor(%q) = %d", v, Minor(v))
		}
	}
}

func TestDataActions(t *testing.T) {
	g := Grant{Permissions: []Permissions{{DataActions: []string{"Microsoft.KeyVault/vaults/secrets/*"}, NotDataActions: []string{"Microsoft.KeyVault/vaults/secrets/delete"}}}}
	if !g.AllowsData("Microsoft.KeyVault/vaults/secrets/getSecret/action") || g.AllowsData("Microsoft.KeyVault/vaults/secrets/delete") || g.Allows("Microsoft.KeyVault/vaults/secrets/getSecret/action") {
		t.Error("data actions are matched wrongly")
	}
	if !g.HasDataUnder("Microsoft.KeyVault/vaults/") || g.HasDataUnder("Microsoft.ContainerService/managedClusters/") {
		t.Error("HasDataUnder")
	}
}

func TestWeekMinuteIgnoresNotation(t *testing.T) {
	want, err := WeekMinute("Sunday", "02:00", "+01:00")
	if err != nil || want != 60 {
		t.Fatalf("%d %v", want, err)
	}
	for _, m := range [][3]string{{"Sunday", "01:00", ""}, {"sunday", "01:00", "+00:00"}, {"Saturday", "20:00", "-05:00"}, {"Sunday", "06:30", "+05:30"}} {
		if got, err := WeekMinute(m[0], m[1], m[2]); err != nil || got != want {
			t.Errorf("%v: %d %v", m, got, err)
		}
	}
	if got, _ := WeekMinute("Sunday", "00:30", "+01:00"); got != 7*24*60-30 {
		t.Errorf("before the start of the week: %d", got)
	}
	for _, m := range [][3]string{{"Someday", "02:00", ""}, {"Sunday", "2 am", ""}, {"Sunday", "02:00", "CET"}} {
		if _, err := WeekMinute(m[0], m[1], m[2]); err == nil {
			t.Errorf("%v accepted", m)
		}
	}
}
