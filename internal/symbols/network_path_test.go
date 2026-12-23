package symbols

import "testing"

func TestOnOtherMachine(t *testing.T) {
	const share = `\\host\share\app`
	for _, c := range []struct {
		path, root string
		want       bool
	}{
		{`\\host\share`, `C:\app`, true},
		{`//host/share/x.php`, "/srv/app", true},
		{`\/host/share`, "", true},
		{`\\?\UNC\host\share`, `C:\app`, true},
		{`\??\UNC\host\share`, `C:\app`, true},
		{`/??/UNC/host/share`, `C:\app`, true},
		{`C:\app\x.php`, `C:\app`, false},
		{`/srv/app/x.php`, "/srv/app", false},
		{`/?/x.php`, "/srv/app", false},
		{`x\y.php`, "", false},
		{"", "", false},
		{"/", "/", false},
		{share, share, false},
		{`//HOST/share/app/x.php`, share + `\`, false},
		{share + `lication\x.php`, share, false},
		{share + `\src\..\x.php`, share, false},
		{`\\other\share\app\x.php`, share, true},
		{share + `\..\..\..\other\share\x.php`, share, false}, // `..` stops at the share
		{`\\?\UNC\other\share`, `\\?\C:\app`, true},
		{`\\?\C:\app\x.php`, `\\?\C:\app`, false},
		{`//srv/x.php`, "/srv/app", true},
		{`//other/share/../../host/share/app/x.php`, share, true},
		{`///other/share/x.php`, share, true},
		{`///other/share/x.php`, "/srv/app", true},
		{`//./UNC/other/share`, share, true},
		{`\\?\C:\app\..\..\UNC\other\share`, `\\?\C:\app`, true},
		{`\\?\UNC\host\share`, `\\?\C:\app`, true},
		{"//", share, true},
	} {
		if got := OnOtherMachine(c.path, c.root); got != c.want {
			t.Errorf("OnOtherMachine(%q, %q) = %v, want %v", c.path, c.root, got, c.want)
		}
	}
}
