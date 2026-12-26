package session

import (
	"strings"
	"testing"
)

func TestWithOurMenus(t *testing.T) {
	rc := `<mousebind><action name="ShowMenu">
	<menu>root-menu</menu>
	</action></mousebind>
<action name="ShowMenu"><menu>client-list-combined-menu</menu></action>
<action name="ShowMenu"><menu>mine</menu></action>
<menu>
    <file>/no/such/file.xml</file>
    <file>menu.xml</file>
</menu>
`
	want := `<mousebind><action name="Execute"><command>/a&amp;b/aura-menu desktop</command></action></mousebind>
<action name="Execute"><command>/a&amp;b/aura-menu windows</command></action>
<action name="ShowMenu"><menu>mine</menu></action>
<menu>
    <file>menu.xml</file>
</menu>
`
	if got := withOurMenus(rc, "/a&b/aura-menu"); got != want {
		t.Errorf("got:\n%s", got)
	}
	if strings.Contains(withOurMenus(rc, "x"), "root-menu") {
		t.Error("the menu of Openbox is still there")
	}
}
