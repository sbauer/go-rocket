package timeline

import (
	"strings"

	rocket "github.com/sbauer/go-rocket"
)

// actor is one lifetime of a network actor.
type actor struct {
	spawn    *rocket.SpawnedActor
	object   string
	instance int // Matches rocket.ActorTrajectory.Instance for cars and balls.
	start    int
	end      int // The last frame in which the actor is visible.
	removed  bool

	player  int32 // Cars: the linked player actor, or noActor.
	vehicle int32 // Car components: the linked car, or noActor.
	demo    interface{}

	isPlayer bool
	name     string
	uniqueID *rocket.UniqueID

	amount       *float64 // Boost components.
	boosting     bool
	boostChanged bool // The change is not in scan.boost yet.
}

const noActor = -1

type trajectoryKey struct {
	id       int32
	instance int
}

type (
	statChange struct{ frame, field, value int }
	teamScore  struct{ frame, team, score int }
	demolition struct {
		frame            int
		attacker, victim *actor
	}
	boostChange struct {
		frame  int
		player *actor
		amount float64
		active bool
	}
)

// scan holds everything read from a replay's frames, by frame number.
type scan struct {
	replay    *rocket.Replay
	live      map[int32]*actor
	instances map[int32]int

	tracked map[trajectoryKey]*actor // Cars and balls.
	drivers map[*actor]*actor        // The last known player actor of each car.
	stats   map[*actor][]statChange

	scores    []teamScore
	clock     []Clock // Time holds the frame.
	countdown []Countdown
	phases    []Phase
	boost     []boostChange
	demos     []demolition

	changedBoost []*actor
	seconds      *int
	overtime     bool
}

var statFields = map[string]int{
	"TAGame.PRI_TA:MatchScore":   0,
	"TAGame.PRI_TA:MatchGoals":   1,
	"TAGame.PRI_TA:MatchAssists": 2,
	"TAGame.PRI_TA:MatchSaves":   3,
	"TAGame.PRI_TA:MatchShots":   4,
}

func scanFrames(replay *rocket.Replay) *scan {
	s := &scan{
		replay: replay, live: make(map[int32]*actor), instances: make(map[int32]int),
		tracked: make(map[trajectoryKey]*actor), drivers: make(map[*actor]*actor),
		stats: make(map[*actor][]statChange),
	}
	last := len(replay.Frames) - 1
	for frame := range replay.Frames {
		for _, replication := range replay.Frames[frame].Actors {
			id := replication.ActorID
			if replication.Spawn != nil {
				s.spawn(frame, last, id, replication.Spawn)
			}
			if current := s.live[id]; current != nil {
				for _, update := range replication.Attributes {
					s.update(frame, current, s.object(update.ObjectIndex), update.Value)
				}
			}
			if replication.Deleted {
				s.remove(frame, id)
			}
		}
		s.link()
		s.reportBoost(frame)
	}
	return s
}

func (s *scan) object(index int32) string {
	if index < 0 || int(index) >= len(s.replay.Objects) {
		return ""
	}
	return s.replay.Objects[index]
}

// spawn starts an actor lifetime. Keyframes repeat the spawns of live actors,
// which does not start a new one.
func (s *scan) spawn(frame, last int, id int32, spawn *rocket.SpawnedActor) {
	if current := s.live[id]; current != nil {
		same := current.spawn.ObjectIndex == spawn.ObjectIndex &&
			(current.spawn.NameIndex == nil) == (spawn.NameIndex == nil) &&
			(spawn.NameIndex == nil || *current.spawn.NameIndex == *spawn.NameIndex)
		if same {
			return
		}
		s.remove(frame, id)
	}
	spawned := &actor{
		spawn: spawn, object: s.object(spawn.ObjectIndex), start: frame, end: last, player: noActor, vehicle: noActor,
	}
	if spawn.Kind != "" {
		spawned.instance = s.instances[id]
		s.instances[id]++
		s.tracked[trajectoryKey{id, spawned.instance}] = spawned
	}
	s.live[id] = spawned
}

// remove ends an actor lifetime and drops links to its ID, which can be reused.
func (s *scan) remove(frame int, id int32) {
	current := s.live[id]
	if current == nil {
		return
	}
	s.link()
	current.hide(frame)
	current.removed = true
	delete(s.live, id)
	for _, other := range s.live {
		if other.player == id {
			other.player = noActor
		}
		if other.vehicle == id {
			other.vehicle = noActor
		}
	}
}

func (a *actor) hide(frame int) {
	if frame < a.end {
		a.end = frame
	}
}

// link records the player of each car. A car keeps its last known player,
// because the game drops the link when a car is demolished or its player leaves.
func (s *scan) link() {
	for _, car := range s.live {
		if car.spawn.Kind != rocket.TrajectoryKindCar || car.player == noActor {
			continue
		}
		if player := s.live[car.player]; player != nil && player.isPlayer {
			s.drivers[car] = player
		}
	}
}

// reportBoost records changed boost amounts. An amount can arrive before the
// links to its car and player, so it waits until both are known.
func (s *scan) reportBoost(frame int) {
	waiting := s.changedBoost[:0]
	for _, component := range s.changedBoost {
		if component.removed {
			continue
		}
		player := s.drivers[s.live[component.vehicle]]
		if player == nil || component.amount == nil {
			waiting = append(waiting, component)
			continue
		}
		component.boostChanged = false
		s.boost = append(s.boost, boostChange{frame, player, *component.amount, component.boosting})
	}
	s.changedBoost = waiting
}

func (s *scan) changeBoost(component *actor) {
	if !component.boostChanged {
		component.boostChanged = true
		s.changedBoost = append(s.changedBoost, component)
	}
}

func (s *scan) update(frame int, current *actor, attribute string, value interface{}) {
	if field, ok := statFields[attribute]; ok {
		if number, ok := value.(int32); ok {
			s.stats[current] = append(s.stats[current], statChange{frame, field, int(number)})
		}
		return
	}
	if strings.HasPrefix(attribute, "TAGame.Car_TA:ReplicatedDemolish") {
		s.demolish(frame, current, attribute, value)
		return
	}

	switch attribute {
	case "Engine.Pawn:PlayerReplicationInfo":
		if target, ok := value.(rocket.ActiveActor); ok {
			s.link()
			current.player = target.ActorID
			if !target.Active {
				current.player = noActor
			}
		}
	case "TAGame.CarComponent_TA:Vehicle":
		if target, ok := value.(rocket.ActiveActor); ok {
			current.vehicle = target.ActorID
			if !target.Active {
				current.vehicle = noActor
			}
		}
	case "Engine.PlayerReplicationInfo:PlayerName":
		if name, ok := value.(string); ok {
			current.isPlayer, current.name = true, name
		}
	case "Engine.PlayerReplicationInfo:UniqueId":
		if id, ok := value.(rocket.UniqueID); ok {
			current.uniqueID = &id
		}

	case "TAGame.CarComponent_Boost_TA:ReplicatedBoostAmount":
		if amount, ok := value.(byte); ok {
			s.setBoost(current, amount)
		}
	case "TAGame.CarComponent_Boost_TA:ReplicatedBoost":
		if boost, ok := value.(rocket.ReplicatedBoost); ok {
			s.setBoost(current, boost.BoostAmount)
		}
	case "TAGame.CarComponent_TA:ReplicatedActive":
		// The value counts starts and stops, so it is odd while active.
		if count, ok := value.(byte); ok && strings.Contains(current.object, "CarComponent_Boost") {
			current.boosting = count%2 == 1
			s.changeBoost(current)
		}

	case "TAGame.Ball_TA:ReplicatedExplosionData", "TAGame.Ball_TA:ReplicatedExplosionDataExtended":
		current.hide(frame)

	case "Engine.TeamInfo:Score":
		if score, ok := value.(int32); ok {
			switch current.object {
			case "Archetypes.Teams.Team0":
				s.scores = append(s.scores, teamScore{frame, 0, int(score)})
			case "Archetypes.Teams.Team1":
				s.scores = append(s.scores, teamScore{frame, 1, int(score)})
			}
		}
	case "TAGame.GameEvent_Soccar_TA:SecondsRemaining":
		if seconds, ok := value.(int32); ok {
			number := int(seconds)
			s.seconds = &number
			s.reportClock(frame)
		}
	case "TAGame.GameEvent_Soccar_TA:bOverTime":
		if overtime, ok := value.(bool); ok {
			s.overtime = overtime
			s.reportClock(frame)
		}
	case "TAGame.GameEvent_TA:ReplicatedRoundCountDownNumber":
		if number, ok := value.(int32); ok {
			if n := len(s.countdown); n == 0 || s.countdown[n-1].Number != int(number) {
				s.countdown = append(s.countdown, Countdown{frame, int(number)})
			}
		}
	case "TAGame.GameEvent_TA:ReplicatedStateName":
		if index, ok := value.(int32); ok && index >= 0 && int(index) < len(s.replay.Names) {
			name := s.replay.Names[index]
			if n := len(s.phases); n == 0 || s.phases[n-1].Name != name {
				s.phases = append(s.phases, Phase{frame, name})
			}
		}
	}
}

func (s *scan) setBoost(component *actor, amount byte) {
	percent := float64(amount) * 100 / 255
	component.amount = &percent
	s.changeBoost(component)
}

func (s *scan) reportClock(frame int) {
	if s.seconds == nil {
		return
	}
	next := Clock{frame, *s.seconds, s.overtime}
	if n := len(s.clock); n > 0 {
		if s.clock[n-1].Seconds == next.Seconds && s.clock[n-1].Overtime == next.Overtime {
			return
		}
		if s.clock[n-1].Time == frame {
			s.clock[n-1] = next
			return
		}
	}
	s.clock = append(s.clock, next)
}

// demolish hides a demolished car and records who did it. The game repeats the
// attribute at keyframes and clears it later, and also uses it without an
// attacker when a car is removed.
func (s *scan) demolish(frame int, car *actor, attribute string, value interface{}) {
	var attacker, victim rocket.ActiveActor
	switch demo := value.(type) {
	case rocket.Demolition:
		attacker, victim = demo.Attacker, demo.Victim
	case rocket.DemolitionExtended:
		attacker, victim = demo.Attacker, demo.Victim
	case rocket.DemolitionFX:
		attacker, victim = demo.Demolition.Attacker, demo.Demolition.Victim
	}
	if s.live[victim.ActorID] != car || car.demo == value {
		return
	}
	car.demo = value
	car.hide(frame)
	if attribute == "TAGame.Car_TA:ReplicatedDemolishGoalExplosion" || attacker.ActorID == victim.ActorID {
		return
	}
	s.link()
	by, of := s.drivers[s.live[attacker.ActorID]], s.drivers[car]
	if by != nil && of != nil {
		s.demos = append(s.demos, demolition{frame, by, of})
	}
}
