package packages

import (
	"reflect"
	"testing"
)

// Each package of a collision is told the other one, for the kind and name they share; a package that
// collides with nobody has no entry (ui list attaches this; kton-review on #293).
func TestCollisionsByPackage_TellsEachPackageTheOther(t *testing.T) {
	a := Source{Package: "sha256:a", Name: "dryrun1.triage", Dir: "/r/.kton/packages/dryrun1.triage@rul2"}
	b := Source{Package: "sha256:b", Name: "dryrun2.triage", Dir: "/r/.kton/packages/dryrun2.triage@642dc76"}
	voc := &Vocabulary{Collisions: []Collision{{Kind: "template", Name: "triage-rule", Sources: []Source{a, b}}}}
	got := CollisionsByPackage(voc)
	want := map[string][]PackageCollision{
		"sha256:a": {{With: "dryrun2.triage@642dc76", Kind: "template", Name: "triage-rule"}},
		"sha256:b": {{With: "dryrun1.triage@rul2", Kind: "template", Name: "triage-rule"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if n := len(CollisionsByPackage(&Vocabulary{})); n != 0 {
		t.Fatalf("no collisions, no entries; got %d", n)
	}
	if n := len(CollisionsByPackage(nil)); n != 0 {
		t.Fatalf("a nil vocabulary has no collisions; got %d", n)
	}
}
