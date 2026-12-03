package dissect

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rs/zerolog/log"
)

type MatchUpdateType int

//go:generate stringer -type=MatchUpdateType
const (
	Kill MatchUpdateType = iota
	Death
	DefuserPlantStart
	DefuserPlantComplete
	DefuserDisableStart
	DefuserDisableComplete
	LocateObjective
	OperatorSwap
	Battleye
	PlayerLeave
	Other
)

type MatchUpdate struct {
	Type          MatchUpdateType `json:"type"`
	Username      string          `json:"username,omitempty"`
	Target        string          `json:"target,omitempty"`
	Headshot      *bool           `json:"headshot,omitempty"`
	Time          string          `json:"time"`
	TimeInSeconds float64         `json:"timeInSeconds"`
	Message       string          `json:"message,omitempty"`
	Operator      Operator        `json:"operator,omitempty"`
	// Kills and deaths read from feed rows (Y11S2+) carry the death tick (see resolveDeaths), the
	// phase and the precise timer reading there; TimeInSeconds is then that reading's whole second.
	Tick     int     `json:"tick,omitempty"`
	Phase    string  `json:"phase,omitempty"`
	Clock    float64 `json:"clock,omitempty"`
	TeamKill bool    `json:"teamKill,omitempty"`
	// CreditedTo names the player the scoreboard credits with this death's kill when that is not
	// Username: the scoreboard credits the player who downed the victim, the kill feed names the one
	// who finished them (HealthDown.DownedBy). Also set on a Death row when a downed player bled out.
	CreditedTo string `json:"creditedTo,omitempty"`
	Weapon     string `json:"weapon,omitempty"` // hash of the killing weapon or gadget (hex)
	// WeaponName names Weapon (weapons_generated.go); WeaponSlot is the killer's loadout slot holding
	// it, empty for items outside the loadout (projectiles, explosions, melee, falls).
	WeaponName string      `json:"weaponName,omitempty"`
	WeaponSlot LoadoutSlot `json:"weaponSlot,omitempty"`
	// Whether the killer or the victim hung on a rappel rope at the kill tick (rappel.go; needs movement).
	KillerOnRappel bool `json:"killerOnRappel,omitempty"`
	VictimOnRappel bool `json:"victimOnRappel,omitempty"`
	// Seconds is the frame time table's time at Tick (Reader.TickSeconds).
	Seconds float64 `json:"seconds,omitempty"`
	// From is "timeline" when the row (Team Deathmatch) or its killer (a feed row without a killer name)
	// comes from the timeline channel (timeline_fill.go).
	From   string `json:"from,omitempty"`
	offset int    // byte offset of the entry in the decompressed replay (0 if unknown): its order in time
}

func (r *Reader) recordKillUpdate(u MatchUpdate) {
	killerIdx := r.PlayerIndexByUsername(u.Username)
	targetIdx := r.PlayerIndexByUsername(u.Target)
	if killerIdx >= 0 && targetIdx >= 0 && !u.TeamKill &&
		r.Header.Players[killerIdx].TeamIndex == r.Header.Players[targetIdx].TeamIndex {
		return
	}
	for _, val := range r.MatchFeedback {
		if val.Type != Kill && val.Type != Death {
			continue
		}
		if val.Target == u.Target || (val.Type == Death && val.Username == u.Target) {
			return
		}
	}
	if u.offset == 0 {
		u.offset = r.offset
	}
	r.MatchFeedback = append(r.MatchFeedback, u)
	log.Debug().Interface("match_update", u).Send()
}

func (i MatchUpdateType) MarshalJSON() (text []byte, err error) {
	return json.Marshal(stringerIntMarshal{
		Name: i.String(),
		ID:   int(i),
	})
}

func (i *MatchUpdateType) UnmarshalJSON(data []byte) (err error) {
	var x stringerIntMarshal
	if err = json.Unmarshal(data, &x); err != nil {
		return
	}
	*i = MatchUpdateType(x.ID)
	return
}

var activity2 = []byte{0x00, 0x00, 0x00, 0x22, 0xe3, 0x09, 0x00, 0x79}
var killIndicator = []byte{0x22, 0xd9, 0x13, 0x3c, 0xba}

// readMatchFeedback reads feed messages before Y11S2; later versions use readY11S2FeedRow.
func readMatchFeedback(r *Reader) error {
	if r.Header.CodeVersion >= Y9S1Update3 {
		if err := r.Skip(38); err != nil {
			return err
		}
	} else if r.Header.CodeVersion >= Y9S1 {
		if err := r.Skip(9); err != nil {
			return err
		}
		valid, err := r.Int()
		if err != nil {
			return err
		}
		if valid != 4 {
			return errors.New("match feedback failed valid check")
		}
		if err := r.Skip(24); err != nil {
			return err
		}
	} else {
		if err := r.Skip(1); err != nil {
			return err
		}
		if err := r.Seek(activity2); err != nil {
			return err
		}
	}
	size, err := r.Int()
	if err != nil {
		return err
	}
	if size == 0 { // kill or an unknown indicator at start of match
		killTrace, err := r.Bytes(5)
		if err != nil {
			return err
		}
		if !bytes.Equal(killTrace, killIndicator) {
			log.Debug().Hex("killTrace", killTrace).Send()
			return nil
		}
		username, err := r.String()
		if err != nil {
			return err
		}
		empty := len(username) == 0
		if empty {
			log.Debug().Str("warn", "kill username empty").Send()
		}
		// No idea what these 15 bytes mean (kill type?)
		if err = r.Skip(15); err != nil {
			return err
		}
		target, err := r.String()
		if err != nil {
			return err
		}
		if empty && len(target) > 0 {
			u := MatchUpdate{
				Type:          Death,
				Username:      target,
				Time:          r.timeRaw,
				TimeInSeconds: r.time,
				offset:        r.offset,
			}
			r.MatchFeedback = append(r.MatchFeedback, u)
			log.Debug().Interface("match_update", u).Send()
			log.Debug().Msg("kill username empty because of death")
			return nil
		} else if empty {
			return nil
		}
		u := MatchUpdate{
			Type:          Kill,
			Username:      username,
			Target:        target,
			Time:          r.timeRaw,
			TimeInSeconds: r.time,
		}
		if err = r.Skip(56); err != nil {
			return err
		}
		headshot, err := r.Int()
		if err != nil {
			return err
		}
		headshotPtr := new(bool)
		if headshot == 1 {
			*headshotPtr = true
		}
		u.Headshot = headshotPtr
		r.recordKillUpdate(u)
		return nil
	}
	// TODO: Y9S1 may have removed or modified other match feedback options
	if r.Header.CodeVersion >= Y9S1 {
		return nil
	}
	b, err := r.Bytes(size)
	if err != nil {
		return err
	}
	msg := string(b)
	t := Other
	if strings.Contains(msg, "bombs") || strings.Contains(msg, "objective") {
		t = LocateObjective
	}
	if strings.Contains(msg, "BattlEye") {
		t = Battleye
	}
	if strings.Contains(msg, "left") {
		t = PlayerLeave
	}
	username := strings.Split(msg, " ")[0]
	if t == Other {
		username = ""
	} else {
		msg = ""
	}
	u := MatchUpdate{
		Type:          t,
		Username:      username,
		Target:        "",
		Time:          r.timeRaw,
		TimeInSeconds: r.time,
		Message:       msg,
		offset:        r.offset,
	}
	r.MatchFeedback = append(r.MatchFeedback, u)
	log.Debug().Interface("match_update", u).Send()
	return nil
}

func (r *Reader) recordDeathUpdate(u MatchUpdate) {
	for _, val := range r.MatchFeedback {
		switch val.Type {
		case Kill:
			if val.Target == u.Username {
				return
			}
		case Death:
			if val.Username == u.Username {
				return
			}
		}
	}
	u.offset = r.offset
	r.MatchFeedback = append(r.MatchFeedback, u)
	log.Debug().Interface("match_update", u).Send()
}
