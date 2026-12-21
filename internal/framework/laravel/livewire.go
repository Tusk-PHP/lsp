package laravel

import "github.com/Tusk-PHP/lsp/internal/framework/livewire"

// livewireLocations returns the directories Livewire 4 registers as
// locations for views and anonymous components (see livewire.Config).
// known is false when an entry can't be read, so a view or component may
// live anywhere.
func livewireLocations(root string) (dirs []string, known bool) {
	c := livewire.ReadConfig(root)
	return c.Locations, c.LocationsKnown
}
