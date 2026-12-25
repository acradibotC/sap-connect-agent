package adt

import (
	"strings"
	"testing"
)

// The transport layer was a constant "" in the creation document, so a system
// that insists on one answered TR427 whatever the caller passed.
func TestPackageCreateBodyTransport(t *testing.T) {
	for _, tc := range []struct {
		name, pkg, component, layer  string
		wantComponent, wantLayerAttr string
	}{
		{"transportable", "ZDEMO", "HOME", "ZDEV", `pack:name="HOME"`, `<pack:transportLayer pack:name="ZDEV"/>`},
		{"transportable without a layer", "ZDEMO", "HOME", "", `pack:name="HOME"`, `<pack:transportLayer pack:name=""/>`},
		{"local ignores both", "$ZDEMO", "HOME", "ZDEV", `pack:name="LOCAL"`, `<pack:transportLayer pack:name=""/>`},
		{"values are escaped", "ZDEMO", `A"B`, `C&D`, `pack:name="A&quot;B"`, `<pack:transportLayer pack:name="C&amp;D"/>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := buildCreateObjectBody(CreateObjectOptions{
				ObjectType: ObjectTypePackage, Name: tc.pkg, Description: "Demo", PackageName: "ZPARENT",
				SoftwareComponent: tc.component, TransportLayer: tc.layer,
			}, objectTypes[ObjectTypePackage], "DEVELOPER")
			for _, want := range []string{
				"<pack:softwareComponent " + tc.wantComponent + "/>", tc.wantLayerAttr,
				`<pack:superPackage adtcore:name="ZPARENT"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("body lacks %s:\n%s", want, body)
				}
			}
		})
	}
}
