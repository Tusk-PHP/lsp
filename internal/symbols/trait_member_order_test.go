package symbols

import "testing"

func TestARealTraitMemberWinsOverATag(t *testing.T) {
	const traits = `<?php
/**
 * @property int $width
 * @method int size()
 * @property int $only
 */
trait Tagged {}
trait Real { public int $width = 1; public function size(): int { return 1; } }
`
	for _, use := range []string{"Tagged, Real", "Real, Tagged"} {
		idx := NewIndex()
		idx.IndexFile("file:///a.php", traits+"class Image { use "+use+"; }\n/** @property int $width */\nclass Own { use Real; }\n")
		for name, want := range map[string]string{"$width": "Real::$width", "size": "Real::size", "$only": "Tagged::$only"} {
			if got := idx.ClassMembersNamed("Image", name); len(got) == 0 || got[0].FQN != want {
				t.Errorf("use %s: %s is %v, want %s", use, name, got, want)
			}
			for _, m := range idx.TraitMembers("Image") {
				if m.Name == name {
					if m.FQN != want {
						t.Errorf("use %s: the first %s of the traits is %s, want %s", use, name, m.FQN, want)
					}
					break
				}
			}
		}
		// A class's own tag still describes what it inherits.
		if got := idx.ClassMembersNamed("Own", "$width"); len(got) == 0 || got[0].FQN != "Own::$width" {
			t.Errorf("Own::$width is %v", got)
		}
	}
}
