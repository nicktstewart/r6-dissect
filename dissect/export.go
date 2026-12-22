package dissect

// RoundExport is the JSON shape of one round: the header plus everything Read decoded. The CLI and the
// WebAssembly build both write it.
type RoundExport struct {
	Header
	MatchFeedback []MatchUpdate      `json:"matchFeedback"`
	PlayerStats   []PlayerRoundStats `json:"stats"`
	Bans          []Ban              `json:"bans"`
	Movement      []PlayerMovement   `json:"movement,omitempty"`
	Entities      []WorldEntity      `json:"entities,omitempty"`
	Defuser       []DefuserAction    `json:"defuserActions,omitempty"`
	Carriers      []DefuserCarry     `json:"defuserCarriers,omitempty"`
	Destruction   []DestructionHit   `json:"destructionHits,omitempty"`
	Effects       []SurfaceEffect    `json:"surfaceEffects,omitempty"`
	Holes         []Hole             `json:"holes,omitempty"`
	Damage        []Damage           `json:"damage,omitempty"`
	Blasts        []Blast            `json:"blasts,omitempty"`
	Cuts          []Cut              `json:"cuts,omitempty"`
	CutObjects    []CutObject        `json:"cutObjects,omitempty"`
	MapStates     []MapState         `json:"mapStates,omitempty"`
	Views         []View             `json:"views,omitempty"`
	Deaths        []PlayerDeath      `json:"deaths,omitempty"`
	Scoreboard    []ScoreboardRow    `json:"scoreboard,omitempty"`
	Rappels       []Rappel           `json:"rappels,omitempty"`
	RappelFrames  []RappelFrame      `json:"rappelFrames,omitempty"`
	RappelRopes   int                `json:"rappelRopes,omitempty"`
	Health        []PlayerHealth     `json:"health,omitempty"`
	Melee         []MeleeSwing       `json:"melee,omitempty"`
	Timeline      []TimelineEvent    `json:"timeline,omitempty"`
	Pings         []Ping             `json:"pings,omitempty"`
	Decals        []Decal            `json:"decals,omitempty"`
	Reloads       []Reload           `json:"reloads,omitempty"`
	Weapons       []PlayerWeapon     `json:"weapons,omitempty"`
	Shots         []Shot             `json:"shots,omitempty"`
	Duels         []Duel             `json:"duels,omitempty"`
	Sounds        []Sound            `json:"sounds,omitempty"`
	VisualEffects []VisualEffect     `json:"effects,omitempty"`
	Actions       []PlayerAction     `json:"actions,omitempty"`
	Trace         *Trace             `json:"trace,omitempty"`
}

// Export collects the round after Read.
func (r *Reader) Export() RoundExport {
	return RoundExport{
		r.Header,
		r.MatchFeedback,
		r.PlayerStats(),
		r.Bans,
		r.Movement,
		r.Entities,
		r.DefuserActions,
		r.DefuserCarriers,
		r.DestructionHits,
		r.SurfaceEffects,
		r.Holes,
		r.Damage,
		r.Blasts,
		r.Cuts,
		r.CutObjects,
		r.MapStates,
		r.Views,
		r.Deaths,
		r.ScoreboardRows,
		r.Rappels,
		r.RappelFrames,
		r.RappelRopes,
		r.Health,
		r.Melee,
		r.Timeline,
		r.Pings,
		r.Decals,
		r.Reloads,
		r.Weapons,
		r.Shots,
		r.Duels,
		r.Sounds,
		r.VisualEffects,
		r.Actions,
		r.Trace,
	}
}
