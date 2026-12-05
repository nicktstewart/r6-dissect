package dissect

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"
)

type Header struct {
	GameVersion            string    `json:"gameVersion"`
	CodeVersion            int       `json:"codeVersion"`
	Timestamp              time.Time `json:"timestamp"`
	MatchType              MatchType `json:"matchType"`
	Map                    Map       `json:"map"`
	Site                   string    `json:"site,omitempty"`
	RecordingPlayerID      uint64    `json:"recordingPlayerID"`
	RecordingProfileID     string    `json:"recordingProfileID,omitempty"`
	AdditionalTags         string    `json:"additionalTags"`
	GameMode               GameMode  `json:"gamemode"`
	RoundsPerMatch         int       `json:"roundsPerMatch"`
	RoundsPerMatchOvertime int       `json:"roundsPerMatchOvertime"`
	RoundNumber            int       `json:"roundNumber"`
	OvertimeRoundNumber    int       `json:"overtimeRoundNumber"`
	Teams                  [2]Team   `json:"teams"`
	Players                []Player  `json:"players"`
	GMSettings             []int     `json:"gmSettings"`
	PlaylistCategory       int       `json:"playlistCategory,omitempty"`
	MatchID                string    `json:"matchID"`

	// EndTime is the container's endtime (Unix milliseconds), read with the frame time table
	// (frametime.go); nil when the replay has none.
	EndTime *time.Time `json:"endTime,omitempty"`

	// ResultInferred: the recording ended before the round's result (a client that dropped and
	// reconnected), so the winner comes from the next round's starting scores (match_split.go).
	ResultInferred bool `json:"resultInferred,omitempty"`
}

type Team struct {
	Name          string       `json:"name"`
	StartingScore int          `json:"startingScore"`
	Score         int          `json:"score"`
	Won           bool         `json:"won"`
	WinCondition  WinCondition `json:"winCondition,omitempty"`
	Role          TeamRole     `json:"role,omitempty"`
}

type Player struct {
	ID           uint64   `json:"id,omitempty"`
	ProfileID    string   `json:"profileID,omitempty"` // Ubisoft stats identifier
	Username     string   `json:"username"`
	TeamIndex    int      `json:"teamIndex"`
	Operator     Operator `json:"operator"`
	HeroName     int      `json:"heroName,omitempty"`
	Alliance     int      `json:"alliance"`
	RoleImage    int      `json:"roleImage,omitempty"`
	RoleName     string   `json:"roleName,omitempty"`
	RolePortrait int      `json:"rolePortrait,omitempty"`
	Spawn        string   `json:"spawn,omitempty"`
	Role         TeamRole `json:"role,omitempty"`             // the side of the player's team this round
	Loadout      *Loadout `json:"loadout,omitempty" deep:"-"` // Y11S2+, see loadout.go
	// ReplacedBy names the substitute who took this player's slot (both share the player ID; see
	// substitutes.go). The player left before this round; their kills and deaths are the substitute's.
	ReplacedBy string `json:"replacedBy,omitempty" deep:"-"`
	DissectID  []byte `json:"-" deep:"-"` // dissect player id at end of packet (4 bytes)
	uiID       uint64 `json:"-" deep:"-"`
}

type stringerIntMarshal struct {
	Name string `json:"name"`
	ID   int    `json:"id"`
}

type MatchType int
type GameMode int
type Map int
type WinCondition string
type TeamRole string
type Operator uint64

//go:generate stringer -type=MatchType
//go:generate stringer -type=GameMode
//go:generate stringer -type=Map
//go:generate stringer -type=Operator
//go:generate go run ./genops.go -type=Operator -atkval=Attack -defval=Defense
const (
	QuickMatch       MatchType = 1
	Ranked           MatchType = 2 // through Y11S3 the one ranked playlist; Y11S4~: Ranked Flex (a flex match on 2026-12-02)
	CustomGameLocal  MatchType = 3
	CustomGameOnline MatchType = 4
	UnrankedY11S4    MatchType = 7  // Y11S4~: Unranked (an unranked Bomb match on Outback, 2026-12-03)
	Standard         MatchType = 8  // Y8S3~Y10S1
	Unranked         MatchType = 9  // Y10S2~Y11S3
	TeamDeathmatch   MatchType = 13 // Y11S4~: Team Deathmatch (one 10-minute round on Emerald Plains, 2026-12-03)
	RankedSoloDuo    MatchType = 22 // Y11S4~: Ranked Solo/Duo (a solo/duo match on 2026-12-02); Y11S3 ranked was 2

	Bomb                 GameMode = 327933806
	SecureArea           GameMode = 1983085217
	Hostage              GameMode = 2838806006
	TeamDeathmatchMode   GameMode = 32905809967 // Y11S4 Team Deathmatch
	QuickMatchBomb       GameMode = 400168582901
	QuickMatchSecureArea GameMode = 400321940654 // Y11S4 Quick Match on Kafe, no bomb site (2026-12-03)

	ClubHouse          Map = 837214085
	KafeDostoyevsky    Map = 1378191338
	Kanal              Map = 1460220617
	Yacht              Map = 1767965020
	PresidentialPlane  Map = 2609218856
	ConsulateY7        Map = 2609221242
	BartlettU          Map = 2697268122
	Coastline          Map = 42090092951
	Tower              Map = 53627213396
	Villa              Map = 88107330328
	Fortress           Map = 126196841359
	HerefordBase       Map = 127951053400
	ThemePark          Map = 199824623654
	Oregon             Map = 231702797556
	House              Map = 237873412352
	Chalet             Map = 259816839773
	Skyscraper         Map = 276279025182
	Border             Map = 305979357167
	Favela             Map = 329867321446
	Bank               Map = 355496559878
	Outback            Map = 362605108559
	EmeraldPlains      Map = 365284490964
	StadiumBravo       Map = 270063334510
	NighthavenLabs     Map = 378595635123
	Consulate          Map = 379218689149
	Lair               Map = 388073319671
	FortressY10        Map = 398899676157
	Stadium2020        Map = 405306299908
	VillaY10           Map = 409325881472
	CoastlineY10       Map = 436375283234
	KanalY11           Map = 441408792952 // Kanal in a Y11S4 custom game (2026-12-02); the older Kanal is 1460220617
	OutbackY11         Map = 441825219764 // Outback in a Y11S4 custom game (2026-12-02); the older Outback is 362605108559
	BankY10            Map = 413779563590
	BorderY10          Map = 407987100456
	ChaletY10          Map = 407558616688
	ClubHouseY10       Map = 407193663917
	KafeDostoyevskyY10 Map = 413845419788
	LairY10            Map = 417890697769
	NighthavenLabsY10  Map = 418119057546
	ConsulateY10       Map = 418126004176
	CalypsoCasino      Map = 419965653950
	OregonY11          Map = 434715462383 // Oregon in ranked since at least Y11S2 (2026-06-06) and in Y11S4; the older Oregon is 231702797556
	EmeraldPlainsY11   Map = 441842102525 // Emerald Plains in a Y11S4 Team Deathmatch (2026-12-03); named by SorrowXXX/r6-rec-reverse#2

	// World IDs listed by SorrowXXX/r6-rec-reverse#2 (format/catalogs.go) that no replay checked here has used
	// yet. The names are theirs; the season suffixes follow the ID order of the IDs seen in replays.
	CloseQuarter         Map = 376550097074
	SkyscraperY10        Map = 423767322185
	ThemeParkY11         Map = 430788891316
	PresidentialPlaneY11 Map = 439976373310
	HouseY11             Map = 446546313105
	ShootingRange        Map = 446929267545
	StadiumBravoY11      Map = 447442858240
	StadiumAlpha         Map = 447445273533
	FavelaY11            Map = 453996545976
	TowerY11             Map = 454245490351
	YachtY11             Map = 454336658645

	KilledOpponents  WinCondition = "KilledOpponents"
	SecuredArea      WinCondition = "SecuredArea" // TODO
	DisabledDefuser  WinCondition = "DisabledDefuser"
	DefusedBomb      WinCondition = "DefusedBomb"
	ExtractedHostage WinCondition = "ExtractedHostage" // TODO
	Time             WinCondition = "Time"

	Attack  TeamRole = "Attack"
	Defense TeamRole = "Defense"

	Recruit     Operator = 359656345734
	Castle      Operator = 92270642682 // May technically refer to the op icon?
	Aruni       Operator = 104189664704
	Kaid        Operator = 161289666230
	Mozzie      Operator = 174977508820
	Pulse       Operator = 92270642708
	Ace         Operator = 104189664390
	Echo        Operator = 92270642214
	Azami       Operator = 378305069945
	Solis       Operator = 391752120891
	Capitao     Operator = 92270644215
	Zofia       Operator = 92270644189
	Dokkaebi    Operator = 92270644267
	Warden      Operator = 104189662920
	Mira        Operator = 92270644319
	Sledge      Operator = 92270642344
	Melusi      Operator = 104189664273
	Bandit      Operator = 92270642526
	Valkyrie    Operator = 92270642188
	Rook        Operator = 92270644059
	Kapkan      Operator = 92270641980
	Zero        Operator = 291191151607
	Iana        Operator = 104189664038
	Ash         Operator = 92270642656
	Blackbeard  Operator = 92270642136
	Osa         Operator = 288200867444
	Thorn       Operator = 373711624351
	Jager       Operator = 92270642604
	Kali        Operator = 104189663920
	Thermite    Operator = 92270642760
	Brava       Operator = 288200866821
	Amaru       Operator = 104189663607
	Ying        Operator = 92270642292
	Lesion      Operator = 92270642266
	Doc         Operator = 92270644007
	Lion        Operator = 104189661861
	Fuze        Operator = 92270642032
	Smoke       Operator = 92270642396
	Vigil       Operator = 92270644293
	Mute        Operator = 92270642318
	Goyo        Operator = 104189663698
	Wamai       Operator = 104189663803
	Ela         Operator = 92270644163
	Montagne    Operator = 92270644033
	Nokk        Operator = 104189663024
	Alibi       Operator = 104189662071
	Finka       Operator = 104189661965
	Caveira     Operator = 92270644241
	Nomad       Operator = 161289666248
	Thunderbird Operator = 288200867351
	Sens        Operator = 384797789346
	IQ          Operator = 92270642578
	Blitz       Operator = 92270642539
	Hibana      Operator = 92270642240
	Maverick    Operator = 104189662384
	Flores      Operator = 328397386974
	Buck        Operator = 92270642474
	Twitch      Operator = 92270644111
	Gridlock    Operator = 174977508808
	Thatcher    Operator = 92270642422
	Glaz        Operator = 92270642084
	Jackal      Operator = 92270644345
	Grim        Operator = 374667788042
	Tachanka    Operator = 291437347686
	Oryx        Operator = 104189664155
	Frost       Operator = 92270642500
	Maestro     Operator = 104189662175
	Clash       Operator = 104189662280
	Fenrir      Operator = 288200867339
	Ram         Operator = 395943091136
	Tubarao     Operator = 288200867549
	Deimos      Operator = 374667787816
	Striker     Operator = 409899350463
	Sentry      Operator = 409899350403
	Skopos      Operator = 386098331713
	Rauora      Operator = 386098331923
	Denari      Operator = 374667787937
	SolidSnake  Operator = 444310693746
	Noor        Operator = 456757346397
)

// duplicated code here could be avoided by defining a generic function accepting any Number type.
// that kind of constraint is still experimental though (as of Go 1.20.2): https://pkg.go.dev/golang.org/x/exp/constraints

func (i MatchType) MarshalJSON() (text []byte, err error) {
	return json.Marshal(stringerIntMarshal{
		Name: i.String(),
		ID:   int(i),
	})
}

func (i *MatchType) UnmarshalJSON(data []byte) (err error) {
	var x stringerIntMarshal
	if err = json.Unmarshal(data, &x); err != nil {
		return
	}
	*i = MatchType(x.ID)
	return
}

func (i GameMode) MarshalJSON() (text []byte, err error) {
	return json.Marshal(stringerIntMarshal{
		Name: i.String(),
		ID:   int(i),
	})
}

func (i *GameMode) UnmarshalJSON(data []byte) (err error) {
	var x stringerIntMarshal
	if err = json.Unmarshal(data, &x); err != nil {
		return
	}
	*i = GameMode(x.ID)
	return
}

func (i Map) MarshalJSON() (text []byte, err error) {
	return json.Marshal(stringerIntMarshal{
		Name: i.String(),
		ID:   int(i),
	})
}

func (i *Map) UnmarshalJSON(data []byte) (err error) {
	var x stringerIntMarshal
	if err = json.Unmarshal(data, &x); err != nil {
		return
	}
	*i = Map(x.ID)
	return
}

func (i Operator) MarshalJSON() (text []byte, err error) {
	return json.Marshal(stringerIntMarshal{
		Name: i.Name(),
		ID:   int(i),
	})
}

func (i *Operator) UnmarshalJSON(data []byte) (err error) {
	var x stringerIntMarshal
	if err = json.Unmarshal(data, &x); err != nil {
		return
	}
	*i = Operator(x.ID)
	return
}

func (h Header) RecordingPlayer() Player {
	for _, val := range h.Players {
		if val.ID == h.RecordingPlayerID {
			return val
		}
	}
	return Player{}
}

func testFileCompression(in *bufio.Reader) (chunkedCompression bool, err error) {
	magic, err := in.Peek(4)
	if err != nil {
		return false, err
	}
	if bytes.Equal(magic, []byte{0x28, 0xB5, 0x2F, 0xFD}) {
		return false, nil
	} else if bytes.Equal(magic, []byte{0x64, 0x69, 0x73, 0x73}) {
		return true, nil
	}
	return false, ErrInvalidFile
}

// readHeaderMagic reads the header magic of the reader
// and validates the dissect format.
// If there is an error, it will be of type *ErrInvalidFile.
func (r *Reader) readHeaderMagic() error {
	// Checks for the dissect header.
	b, err := r.Bytes(7)
	if err != nil {
		return err
	}
	if string(b[:7]) != "dissect" {
		return ErrInvalidFile
	}
	// Skips to the end of the unknown dissect versioning scheme.
	// Probably will be replaced later when more info is uncovered.
	// We are skipping to the end of the second sequence of 7 0x00 bytes
	// where the string values are stored.
	n := 0
	t := 0
	for t != 2 {
		b, err := r.Bytes(1)
		if err != nil {
			return err
		}
		if b[0] == 0x00 {
			if n != 6 {
				n++
			} else {
				n = 0
				t++
			}
		} else if n > 0 {
			n = 0
		}
	}
	return nil
}

func (r *Reader) readHeader() (Header, error) {
	props := make(map[string]string)
	gmSettings := make([]int, 0)
	players := make([]Player, 0)
	// Loops until the last property is mapped.
	currentPlayer := Player{}
	playerData := false
	for pairs, lastProp := 0, false; !lastProp; pairs++ {
		if r.container.version == 4 && pairs == r.container.pairs {
			break // V4 (Y6S1) pairs end with id, without teamscore1 (container.go)
		}
		k, err := r.readHeaderString()
		if err != nil {
			return Header{}, err
		}
		v, err := r.readHeaderString()
		if err != nil {
			return Header{}, err
		}
		if k == "playerid" {
			if playerData {
				players = append(players, currentPlayer)
			}
			playerData = true
			currentPlayer = Player{}
		}
		if (k == "playlistcategory" || k == "id") && playerData {
			players = append(players, currentPlayer)
			playerData = false
		}
		if !playerData {
			if k != "gmsetting" {
				props[k] = v
			} else {
				n, err := strconv.Atoi(v)
				if err != nil {
					return Header{}, err
				}
				gmSettings = append(gmSettings, n)
			}
		} else {
			switch k {
			case "playerid":
				n, err := strconv.ParseUint(v, 10, 64)
				if err != nil {
					return Header{}, err
				}
				currentPlayer.ID = n
			case "playername":
				currentPlayer.Username = v
			case "team":
				n, err := strconv.Atoi(v)
				if err != nil {
					return Header{}, err
				}
				currentPlayer.TeamIndex = n
			case "heroname":
				n, err := strconv.Atoi(v)
				if err != nil {
					return Header{}, err
				}
				currentPlayer.HeroName = n
			case "alliance":
				n, err := strconv.Atoi(v)
				if err != nil {
					return Header{}, err
				}
				currentPlayer.Alliance = n
			case "roleimage":
				n, err := strconv.Atoi(v)
				if err != nil {
					return Header{}, err
				}
				currentPlayer.RoleImage = n
			case "rolename":
				currentPlayer.RoleName = v
			case "roleportrait":
				n, err := strconv.Atoi(v)
				if err != nil {
					return Header{}, err
				}
				currentPlayer.RolePortrait = n
			default:
				props[k] = v
			}
		}
		_, lastProp = props["teamscore1"]
	}
	if playerData {
		players = append(players, currentPlayer)
	}
	if r.container.version == 4 {
		v4HeaderProps(props, r.container.label)
	}
	h := Header{
		Teams:      [2]Team{},
		Players:    players,
		GMSettings: gmSettings,
	}
	// Parse game version
	h.GameVersion = props["version"]
	// Parse code version
	n, err := strconv.Atoi(props["code"])
	if err != nil {
		return h, err
	}
	h.CodeVersion = n
	// Parse timestamp
	t, err := time.Parse("2006-01-02-15-04-05", props["datetime"])
	if err != nil {
		return h, err
	}
	h.Timestamp = t
	// Parse match type
	n, err = strconv.Atoi(props["matchtype"])
	if err != nil {
		return h, err
	}
	h.MatchType = MatchType(n)
	// Parse map
	n, err = strconv.Atoi(props["worldid"])
	if err != nil {
		return h, err
	}
	h.Map = Map(n)
	// Add recording player id
	u, err := strconv.ParseUint(props["recordingplayerid"], 10, 64)
	if err != nil {
		return h, err
	}
	h.RecordingPlayerID = u
	h.RecordingProfileID = props["recordingprofileid"]
	// Add additional tags
	h.AdditionalTags = props["additionaltags"]
	// Parse game mode
	n, err = strconv.Atoi(props["gamemodeid"])
	if err != nil {
		return h, err
	}
	h.GameMode = GameMode(n)
	// Parse rounds per match
	n, err = strconv.Atoi(props["roundspermatch"])
	if err != nil {
		return h, err
	}
	h.RoundsPerMatch = n
	// Parse rounds per match overtime
	n, err = strconv.Atoi(props["roundspermatchovertime"])
	if err != nil {
		return h, err
	}
	h.RoundsPerMatchOvertime = n
	// Parse round number
	n, err = strconv.Atoi(props["roundnumber"])
	if err != nil {
		return h, err
	}
	h.RoundNumber = n
	// Parse overtime round number
	n, err = strconv.Atoi(props["overtimeroundnumber"])
	if err != nil {
		return h, err
	}
	h.OvertimeRoundNumber = n
	// Add team names
	h.Teams[0].Name = props["teamname0"]
	h.Teams[1].Name = props["teamname1"]
	// Add playlist category
	if len(props["playlistcategory"]) > 0 {
		n, err = strconv.Atoi(props["playlistcategory"])
		if err != nil {
			log.Debug().Err(err).Msg("omitting playlistcategory")
		}
		h.PlaylistCategory = n
	}
	// Add match id
	h.MatchID = props["id"]
	if h.CodeVersion >= Y11S2 {
		h.resolveHeaderOperators()
	}
	// Parse team scores
	n, err = strconv.Atoi(props["teamscore0"])
	if err != nil {
		return h, err
	}
	h.Teams[0].Score = n
	n, err = strconv.Atoi(props["teamscore1"])
	if err != nil {
		return h, err
	}
	h.Teams[1].Score = n
	// Parse starting team scores
	if h.CodeVersion >= Y9S4 {
		n, err = strconv.Atoi(props["startingteamscore0"])
		if err != nil {
			return h, err
		}
		h.Teams[0].StartingScore = n
		n, err = strconv.Atoi(props["startingteamscore1"])
		if err != nil {
			return h, err
		}
		h.Teams[1].StartingScore = n
	}
	h.resolveTeamRoles()
	return h, nil
}

// deriveTeamRoles uses the operators chosen by the players to
// determine the team roles
func (r *Reader) deriveTeamRoles() {
	log.Debug().Int("players", len(r.Header.Players)).Msg("deriving team roles")
	if len(r.Header.Players) > 10 {
		log.Warn().Msg("tracked players greater than 10")
	}
	players := r.Header.Players[:0]
	for _, p := range r.Header.Players {
		log.Debug().Interface("player", p).Send()
		if p.Operator != 0 || r.Header.CodeVersion >= Y11S2 {
			players = append(players, p)
			r.Scoreboard.Players = append(r.Scoreboard.Players, ScoreboardPlayer{
				ID: p.DissectID,
			})
		} else {
			log.Warn().Str("username", p.Username).Msg("operator id was 0, removing from list")
		}
	}
	r.Header.Players = players
	r.Header.resolveTeamRoles()
}

// resolveTeamRoles sets each team's role, and every player's, from the operators the players picked:
// in competitive play every operator belongs to one side. All players vote (Recruit and operators
// without a known side abstain): an attacker on team 0 or a defender on team 1 votes for team 0
// attacking, the reverse for team 1 attacking, so one misread operator cannot flip a round. Without
// any vote the header's alliance decides (3 attack, 4 defense in every pro player checked; 0 when
// not recorded). Teams swap
// sides between rounds (halftime, overtime), never within one, so this is per round.
func (h *Header) resolveTeamRoles() {
	if h.MatchType == TeamDeathmatch {
		return // either team picks attackers and defenders alike; there are no sides
	}
	score := 0
	alliance := 0
	for _, p := range h.Players {
		if p.TeamIndex != 0 && p.TeamIndex != 1 {
			continue
		}
		sign := 1 - 2*p.TeamIndex // +1 for team 0, -1 for team 1
		switch p.Alliance {
		case 3:
			alliance += sign
		case 4:
			alliance -= sign
		}
		if p.Operator == Recruit {
			continue
		}
		switch p.Operator.Role() {
		case Attack:
			score += sign
		case Defense:
			score -= sign
		}
	}
	if score == 0 {
		score = alliance
	}
	if score == 0 {
		return // keep whatever roles are set
	}
	attacker := 0
	if score < 0 {
		attacker = 1
	}
	if h.Teams[attacker].Role != "" && h.Teams[attacker].Role != Attack {
		log.Warn().Int("team", attacker).Str("was", string(h.Teams[attacker].Role)).Msg("team role corrected from operators")
	}
	h.Teams[attacker].Role = Attack
	h.Teams[attacker^1].Role = Defense
	for i, p := range h.Players {
		if p.TeamIndex != 0 && p.TeamIndex != 1 {
			continue
		}
		role := h.Teams[p.TeamIndex].Role
		h.Players[i].Role = role
		if opRole := p.Operator.Role(); opRole != "" && p.Operator != Recruit && opRole != role {
			log.Warn().Str("username", p.Username).Str("operator", p.Operator.Name()).Str("team", string(role)).Msg("operator side differs from team role")
		}
		if role == Defense && h.Site != "" {
			h.Players[i].Spawn = h.Site // defenders start at the site, not at a named spawn
		}
	}
}

func (r *Reader) readHeaderString() (string, error) {
	b, err := r.Bytes(1)
	if err != nil {
		return "", err
	}
	len := int(b[0])
	b, err = r.Bytes(7)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(b, strSep) {
		return "", ErrInvalidStringSep
	}
	b, err = r.Bytes(len)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
