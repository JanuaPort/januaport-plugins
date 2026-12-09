package hygiene

import (
	"slices"
	"testing"
)

// Gateway-Container der Box (JanuaPort/januaport#1785): ohne cap_drop und
// no-new-privileges liefe das Gateway mit den Standard-Capabilities von Docker
// und könnte per setuid-Binary Rechte gewinnen. Der Container ist Non-Root und
// braucht keine Capability (Port 8484 liegt über 1024). read_only ist #373.
func TestBoxGatewayContainerIsHardened(t *testing.T) {
	svc := servicesOf(t, parseYAML(t, readFile(t, boxComposePath)))["jnpt"]
	if svc == nil {
		t.Fatal("Dienst jnpt fehlt")
	}
	capDrop, _ := svc["cap_drop"].([]any)
	if len(capDrop) != 1 || capDrop[0] != "ALL" {
		t.Errorf("cap_drop = %v, want [ALL]", svc["cap_drop"])
	}
	if _, ok := svc["cap_add"]; ok {
		t.Error("cap_add am Gateway")
	}
	var opts []string
	raw, _ := svc["security_opt"].([]any)
	for _, o := range raw {
		s, _ := o.(string)
		opts = append(opts, s)
	}
	if !slices.Contains(opts, "no-new-privileges:true") {
		t.Errorf("security_opt = %v, no-new-privileges:true fehlt", opts)
	}
}
