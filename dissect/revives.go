package dissect

// revive tells how a downed player got up, and who did it. The timeline names the reviver, and the player themselves
// when nobody came: they pulled free of a Welcome Mat, stood in a Kóna Station's reach, or have a gadget for it.
// near is the closest living teammate within 2 m.
//
//	revive        a teammate at their side
//	healing_patch Doc's Healing Patch: 100 health at once
//	finka         Finka's boost, from anywhere
//	kona          a Kóna Station
//	welcome_mat   free of the mat, alone
//	armor_pack    Rook's armor, alone
//	self          alone, by something else
func (c *causeScene) revive(near string) (cause, by string) {
	e := &c.events[c.index]
	mate := func(operator string) string {
		for p, op := range c.operator {
			if op == operator && c.team[p] == c.team[c.victim] {
				return p
			}
		}
		return ""
	}
	actor := ""
	for _, t := range c.r.Timeline {
		if t.raw.Kind == tlRevive && t.Target == c.victim && absInt(t.Tick-e.Tick) <= timelineMatchTicks {
			actor = t.Actor
		}
	}
	doc, finka := mate("Doc"), mate("Finka")
	if e.After >= 100 && doc != "" {
		return "healing_patch", doc
	}
	if actor == "" && near == "" && finka != "" {
		return "finka", finka
	}
	if actor == "" {
		if near == "" {
			return "self", c.victim
		}
		return "revive", near
	}
	if actor != c.victim {
		if near == "" && actor == finka {
			return "finka", actor
		}
		return "revive", actor
	}
	if _, ok := c.mat(c.downTick()); ok {
		return "welcome_mat", c.victim
	}
	if by, ok := c.nearest(2.5, func(x *WorldEntity) bool {
		_, there := c.entityAt(x, e.Tick)
		return x.Type == "Kóna Station" && there && c.team[c.ownerOf(x)] == c.team[c.victim]
	}); ok {
		return "kona", by
	}
	if finka == c.victim {
		return "finka", finka
	}
	if mate("Rook") != "" {
		return "armor_pack", c.victim
	}
	return "self", c.victim
}

// downTick is when the victim last went down before the event.
func (c *causeScene) downTick() int {
	for i := c.index; i >= 0; i-- {
		if c.events[i].Type == "down" {
			return c.events[i].Tick
		}
	}
	return c.events[c.index].Tick
}
