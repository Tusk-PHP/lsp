package symbols

import (
	"slices"
	"testing"
)

func shopLoader() *mapLoader {
	return &mapLoader{files: map[string]string{
		`shop\cart`:           "<?php namespace Shop; class Cart extends Base {}",
		`shop\base`:           "<?php namespace Shop; class Base {}",
		`shop\cartitem`:       "<?php namespace Shop; class CartItem {}",
		`shop\admin\cartgrid`: "<?php namespace Shop\\Admin; class CartGrid {}",
		`shop\order`:          "<?php namespace Shop; class Order {}",
	}}
}

var shopClasses = []string{`Shop\Order`, `Shop\CartItem`, `Shop\Base`, `Shop\Admin\CartGrid`, `Shop\Cart`, `Shop\cart_functions`}

func namesFound(idx *Index, prefix string) []string {
	var names []string
	for _, sym := range idx.SearchByPrefix(prefix) {
		names = append(names, sym.FQN)
	}
	slices.Sort(names)
	return names
}

func TestClassesAreLoadedByTheStartOfTheirName(t *testing.T) {
	loader := shopLoader()
	idx := NewIndex()
	idx.SetClassLoader(loader)
	idx.SetLoadableClasses(slices.Clone(shopClasses))

	idx.LoadClassesByPrefix("CART", 10)

	want := []string{`Shop\Admin\CartGrid`, `Shop\Cart`, `Shop\CartItem`}
	if got := namesFound(idx, "cart"); !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
	if slices.Contains(loader.loads, `Shop\Order`) || slices.Contains(loader.loads, `Shop\Base`) {
		t.Errorf("only the classes whose name matches are read, not their parents: %v", loader.loads)
	}

	loads := len(loader.loads)
	idx.LoadClassesByPrefix("cart", 10)
	if len(loader.loads) != loads {
		t.Errorf("a class is read once: %v", loader.loads)
	}
}

func TestLoadingByNameTakesTheClosestNamesUpToTheLimit(t *testing.T) {
	loader := shopLoader()
	idx := NewIndex()
	idx.SetClassLoader(loader)
	idx.SetLoadableClasses(slices.Clone(shopClasses))

	idx.LoadClassesByPrefix("cart", 1)
	if !slices.Equal(loader.loads, []string{`Shop\Cart`}) {
		t.Errorf("the class named exactly that comes first: %v", loader.loads)
	}
}

func TestLoadingByNameNeedsALoaderAndAName(t *testing.T) {
	loader := shopLoader()
	idx := NewIndex()
	idx.SetLoadableClasses(slices.Clone(shopClasses))
	idx.LoadClassesByPrefix("cart", 10)

	idx.SetClassLoader(loader)
	idx.LoadClassesByPrefix("cart", 10)
	idx.SetLoadableClasses(slices.Clone(shopClasses))
	idx.LoadClassesByPrefix("", 10)
	idx.MarkReady()
	idx.LoadClassesByPrefix("cart", 10)
	idx.SetLoadableClasses(slices.Clone(shopClasses))
	idx.LoadClassesByPrefix("cart", 10)
	if len(loader.loads) != 0 {
		t.Errorf("nothing is loaded without a loader, without the names, for no name, or once the index is ready: %v", loader.loads)
	}
}
