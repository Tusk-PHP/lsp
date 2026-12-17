package ast

// ArrayKeyArgAt reads the call argument at offset off when it is an array
// literal and off is on one of its keys: a key being typed (`['lab|' => …]`),
// an item with no key yet (`['lab|']`) or the empty space between items.
// Value, Partial, Text and Quote describe that key, and ArrayKey and
// InArray are set. It reports false for a value of a keyed item, a nested
// array, or an argument that isn't an array.
func ArrayKeyArgAt(tree *File, src string, off uint32) (CallArg, bool) {
	cur := cursor{src: src, off: off, grammar: tree.Version}
	call, args := cur.call(tree)
	if call == nil {
		return CallArg{}, false
	}
	slots := make([]Node, len(args.Args))
	for i, a := range args.Args {
		slots[i] = a
	}
	index, slot, ok := cur.slot(slots)
	if !ok || slot == nil {
		return CallArg{}, false
	}
	arg := slot.(*Arg)
	array, ok := arg.Value.(*Array)
	if !ok || !cur.inBrackets(array.Start, array.End, array.Unclosed) {
		return CallArg{}, false
	}
	items := make([]Node, 0, len(array.Items))
	for _, item := range array.Items {
		if item != nil {
			items = append(items, item)
		}
	}
	_, at, ok := cur.slot(items)
	if !ok {
		return CallArg{}, false
	}
	var key Expr
	if at != nil {
		item := at.(*ArrayItem)
		switch {
		case item.Unpack || item.ByRef:
			return CallArg{}, false
		case item.Key != nil && off <= item.Key.Bounds().End:
			key = item.Key
		case item.Key != nil:
			return CallArg{}, false // on the item's value
		default:
			key = item.Value
		}
	}
	out := CallArg{Call: call, Index: index, InArray: true, ArrayKey: true, src: src, args: args}
	if arg.Name != nil {
		out.Name = arg.Name.Bounds().Text(src)
	}
	cur.callee(call, &out)
	out.Value, out.Partial, out.Text, out.Quote, ok = cur.classify(key)
	if !ok || out.Value == ArgName {
		return CallArg{}, false
	}
	return out, true
}
