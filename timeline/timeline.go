// Package timeline turns a decoded replay into the data a player needs to show
// a match: movement, players, match state, and events.
//
// The recorded frame times are not accurate enough for smooth movement, so the
// times of samples are corrected by up to 0.1 seconds. Positions are only
// rounded. A Timeline can be encoded as JSON.
package timeline

// Version identifies the payload format.
const Version = 1

// Timeline is a match in playback order. Times are milliseconds of playback,
// which starts at zero and leaves out the parts missing from the recording.
//
// Lists of changes are in time order, and each entry holds until the next one.
type Timeline struct {
	Version  int      `json:"version"`
	Map      string   `json:"map"`
	Duration int      `json:"duration"`
	Players  []Player `json:"players"`
	Tracks   []Track  `json:"tracks"`

	Score     []Score     `json:"score"`
	Clock     []Clock     `json:"clock"`
	Countdown []Countdown `json:"countdown"`
	Phases    []Phase     `json:"phases"`
	Boost     []Boost     `json:"boost"`
	Stats     []Stats     `json:"stats"`

	Goals []Goal `json:"goals"`
	Demos []Demo `json:"demos"`
	Cuts  []Cut  `json:"cuts"`

	Pads    []Pad    `json:"pads"`
	Pickups []Pickup `json:"pickups"`
}

// Player is someone who drove a car. Other parts of a Timeline refer to
// players by their index in Timeline.Players.
type Player struct {
	Name string `json:"name"`
	Team *int   `json:"team"` // The last known team: 0 for blue, 1 for orange.
}

// Track is the uninterrupted movement of one car or ball. It is on the field
// from the first of its times until just before End, when a track that continues
// after a cut can start. A track whose End is Timeline.Duration is still on the
// field at that time. The game can briefly give a player two cars at a kickoff.
//
// Times never decrease. If several are equal, the last one applies.
//
// A ball that a car carries, such as in Gridiron, has the movement of the car.
// Its last times can be after End if the car moves on.
//
// Positions and velocities are X, Y, Z triples in Unreal units and Unreal units
// per second. Rotations are X, Y, Z, W quaternions multiplied by RotationScale.
type Track struct {
	Kind       string `json:"kind"`   // "car" or "ball".
	Player     *int   `json:"player"` // Nil for balls and unidentified cars.
	Team       *int   `json:"team"`
	End        int    `json:"end"`
	Times      []int  `json:"t"`
	Positions  []int  `json:"p"`
	Rotations  []int  `json:"q"`
	Velocities []int  `json:"v"`
}

// RotationScale is the factor applied to quaternion components.
const RotationScale = 1000

// Score is the match score from a point in time.
type Score struct {
	Time   int `json:"t"`
	Blue   int `json:"blue"`
	Orange int `json:"orange"`
}

// Clock is the game clock. In overtime it counts up.
type Clock struct {
	Time     int  `json:"t"`
	Seconds  int  `json:"seconds"`
	Overtime bool `json:"overtime"`
}

// Countdown is the number shown before a kickoff.
type Countdown struct {
	Time   int `json:"t"`
	Number int `json:"number"`
}

// Phase is the game's own name for a stage of the match, such as "Countdown",
// "Active", or "PostGoalScored".
type Phase struct {
	Time int    `json:"t"`
	Name string `json:"name"`
}

// Boost is a player's boost, from 0 to 100. The game reports it when boosting
// ends, so while Active it changes gradually to the player's next amount. A
// pickup while Active has two entries with the same time, and the amount jumps
// from the first to the second. The amount is an estimate just before a
// pickup, and when the car is lost or the recording ends while Active.
type Boost struct {
	Time   int     `json:"t"`
	Player int     `json:"player"`
	Amount float64 `json:"amount"`
	Active bool    `json:"active"`
}

// Stats is a player's scoreboard line.
type Stats struct {
	Time    int `json:"t"`
	Player  int `json:"player"`
	Score   int `json:"score"`
	Goals   int `json:"goals"`
	Assists int `json:"assists"`
	Saves   int `json:"saves"`
	Shots   int `json:"shots"`
}

// Goal is a goal and its scorer. Player is nil if the scorer is not in
// Timeline.Players.
type Goal struct {
	Time   int    `json:"t"`
	Team   int    `json:"team"`
	Name   string `json:"name"`
	Player *int   `json:"player"`
}

// Demo is a demolition of one player by another.
type Demo struct {
	Time     int `json:"t"`
	Attacker int `json:"attacker"`
	Victim   int `json:"victim"`
}

// Cut is a point where the recording skips ahead, such as over a goal replay.
type Cut struct {
	Time    int `json:"t"`
	Skipped int `json:"skipped"` // Milliseconds missing from the recording.
}

// Pad is a boost pad that a car took. The game does not say where pads are, so
// Location is where the cars that took it were, on average: an X, Y, Z triple in
// Unreal units that can be off by a few hundred units.
type Pad struct {
	Name     string `json:"name"` // The game's name for it, such as "VehiclePickup_Boost_TA_21".
	Location []int  `json:"p"`
}

// Pickup is a change of a boost pad, which refers to its index in
// Timeline.Pads. All pads are there at the start. While Taken is false the pad
// is back. Player is who took it, and nil when it comes back or when the
// player is not in Timeline.Players.
//
// A pad can come back without the recording saying so, such as while no car
// is near it. It can then be taken again without coming back first, by someone
// in Timeline.Players.
type Pickup struct {
	Time   int  `json:"t"`
	Pad    int  `json:"pad"`
	Taken  bool `json:"taken"`
	Player *int `json:"player"`
}
