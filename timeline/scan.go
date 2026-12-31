package timeline

import (
	"sort"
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
	hidden   bool
	removed  bool

	player  int32 // Cars: the linked player actor, or noActor.
	vehicle int32 // Car components: the linked car, or noActor.
	demo    interface{}

	isPlayer bool
	name     string
	uniqueID *rocket.UniqueID

	sentPickup   bool     // Boost pads: the actor sent a state.
	amount       *float64 // Boost components.
	amountSent   bool     // The amount is not in scan.boost yet.
	boosting     bool
	unlimited    bool
	boostChanged bool   // The change is not in scan.boost yet.
	car, driver  *actor // Whom scan.boost last reported the component for.
}

const (
	noActor  = -1
	onlyBall = -2 // The ball on the field, if there is exactly one.
)

type trajectoryKey struct {
	id       int32
	instance int
}

type (
	statChange struct{ frame, field, value int }
	teamScore  struct{ frame, team, score int }
	demolition struct {
		frame            int
		attackerID       int32
		by, of           *actor // The cars. The attacker's is nil until it spawns.
		attacker, victim driver
	}
	// driver is who drove a car at a certain moment.
	driver struct {
		id     int32  // The linked player actor, or noActor.
		player *actor // Nil until it is linked and has spawned.
	}
	boostChange struct {
		frame       int
		player, car *actor
		amount      float64
		active      bool
		sent        bool // The game sent the amount, not only another state.
		drained     bool // The amount is from before the car last boosted.
		unlimited   bool // The amount does not decrease while active.
		refill      bool // The amount jumps because of a pickup.
		inferred    bool // The game sent the pickup without an amount.
		lost        bool // The car is gone.
	}
	pickupState struct {
		taken bool
		car   int32 // The instigator, which can be noActor even while taken.
		state int
	}
	// padChange is a boost pad being taken or coming back.
	padChange struct {
		frame   int
		pad     string // The object of the pad.
		car     *actor // Who took it. Nil when it comes back or the car is unknown.
		driver  driver // Who drove the car then.
		state   pickupState
		spawned bool // The state came with a new actor for the pad, so it can be old.
	}
	// carry is a period in which a ball is attached to a car.
	carry struct {
		start, end int // The first and last frame.
		car        *actor
	}
	// attachment is a change of the ball that a component holds.
	attachment struct {
		component *actor
		id        int32  // An actor, noActor, or onlyBall.
		ball      *actor // Nil if there is no such ball yet.
	}
)

// scan holds everything read from a replay's frames, by frame number.
type scan struct {
	replay    *rocket.Replay
	live      map[int32]*actor
	instances map[int32]int

	players []*actor                 // In the order they were first named.
	tracked map[trajectoryKey]*actor // Cars and balls.
	drivers map[*actor]*actor        // The last known player actor of each car.
	stats   map[*actor][]statChange

	scores      []teamScore
	clock       []Clock // Time holds the frame.
	countdown   []Countdown
	phases      []Phase
	timer       []Countdown // Only the start and end of each countdown.
	boost       []boostChange
	pads        map[string]pickupState // The last state of each pad, by object.
	padChanges  []*padChange
	openPickups []*padChange // Those whose driver is not known yet.
	newPads     []*actor     // Pad actors that started in the current frame.
	carless     []*padChange // Those of the current frame without a car yet.
	demos       []*demolition
	openDemos   []*demolition      // Those without both players yet.
	carries     map[*actor][]carry // By ball.

	attachments  []attachment      // Of the current frame.
	carrying     map[*actor]*actor // The balls that components hold.
	changedBoost []*actor
	activeBoost  []*actor          // Components of visible cars that are in scan.boost.
	latestBoost  map[*actor]*actor // The last reported component of each player.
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

func newScan(replay *rocket.Replay) *scan {
	return &scan{
		replay: replay, live: make(map[int32]*actor), instances: make(map[int32]int),
		tracked: make(map[trajectoryKey]*actor), drivers: make(map[*actor]*actor),
		stats: make(map[*actor][]statChange), latestBoost: make(map[*actor]*actor),
		carries: make(map[*actor][]carry), carrying: make(map[*actor]*actor), pads: make(map[string]pickupState),
	}
}

func scanFrames(replay *rocket.Replay) *scan {
	s := newScan(replay)
	last := len(replay.Frames) - 1
	for frame := range replay.Frames {
		for _, replication := range replay.Frames[frame].Actors {
			id := replication.ActorID
			if replication.Spawn != nil {
				s.spawn(frame, last, id, replication.Spawn)
			}
			if current := s.live[id]; current != nil {
				for _, update := range replication.Attributes {
					s.update(frame, id, current, s.object(update.ObjectIndex), update.Value)
				}
			}
			if replication.Deleted {
				s.remove(frame, id)
			}
		}
		s.endPadFrame(frame)
		s.link()
		s.dropOpenDemos()
		s.reportBoost(frame)
		s.reportCarries(frame)
	}
	s.markRefills()
	s.endBoost(last)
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
	if strings.Contains(spawned.object, "VehiclePickup_Boost") {
		s.newPads = append(s.newPads, spawned)
	}
	for _, change := range s.carless {
		// The car can follow the pickup in the same frame.
		if change.car == nil && change.state.car == id && spawn.Kind == rocket.TrajectoryKindCar {
			s.credit(change, spawned)
		}
	}
	for _, demo := range s.openDemos {
		// The attacker's car can follow the demolition in the same frame. A later
		// actor with the same ID is not the attacker.
		if demo.by == nil && demo.attackerID == id && demo.frame == frame {
			demo.by = spawned
		}
	}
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
	if !a.hidden {
		a.hidden, a.end = true, frame
	}
}

// link records the player of each car, and of demolitions that still miss one.
// A car keeps its last known player, because the game drops the link when a car
// is demolished or its player leaves. It runs before links change, so that a
// demolition keeps its first known players when someone takes over a car.
func (s *scan) link() {
	for _, car := range s.live {
		if car.spawn.Kind != rocket.TrajectoryKindCar || car.player == noActor {
			continue
		}
		if player := s.live[car.player]; player != nil && player.isPlayer {
			s.drivers[car] = player
		}
	}
	open := s.openDemos[:0]
	for _, demo := range s.openDemos {
		demo.attacker.find(s, demo.by)
		demo.victim.find(s, demo.of)
		if demo.attacker.player == nil || demo.victim.player == nil {
			open = append(open, demo)
		}
	}
	s.openDemos = open
	pickups := s.openPickups[:0]
	for _, change := range s.openPickups {
		change.driver.find(s, change.car)
		if change.driver.player == nil && !change.car.removed {
			pickups = append(pickups, change)
		}
	}
	s.openPickups = pickups
}

// find sets the driver to the player actor that the car is linked to, whose name
// can still be missing, or to the last known one if the link is gone. The first
// link counts, even if its player spawns after someone else took over the car.
func (d *driver) find(s *scan, car *actor) {
	if d.player != nil || car == nil {
		return
	}
	if d.id == noActor {
		d.id = car.player
	}
	if d.id == noActor {
		d.player = s.drivers[car]
	} else {
		d.player = s.live[d.id]
	}
}

// reportBoost records changed boost amounts. An amount can arrive before the
// links to its car and player, so it waits until both are known. Boosting ends
// with the car, whose component can outlive it and repeat its last state.
func (s *scan) reportBoost(frame int) {
	active := s.activeBoost[:0]
	for _, component := range s.activeBoost {
		if component.removed || component.car.hidden {
			// The player can already have another car.
			if s.latestBoost[component.driver] == component {
				s.boost = append(s.boost, boostChange{
					frame: frame, player: component.driver, car: component.car, amount: *component.amount,
					unlimited: component.unlimited, drained: component.boosting, lost: true,
				})
			}
			continue
		}
		active = append(active, component)
	}
	s.activeBoost = active

	waiting := s.changedBoost[:0]
	for _, component := range s.changedBoost {
		if component.removed {
			continue
		}
		car := s.live[component.vehicle]
		if car != nil && car.hidden {
			component.boostChanged = false
			continue
		}
		player := s.drivers[car]
		if player == nil || component.amount == nil {
			waiting = append(waiting, component)
			continue
		}
		component.boostChanged = false
		if component.car == nil {
			s.activeBoost = append(s.activeBoost, component)
		}
		component.car, component.driver = car, player
		s.latestBoost[player] = component
		s.boost = append(s.boost, boostChange{
			frame: frame, player: player, car: car, amount: *component.amount,
			active: component.boosting, sent: component.amountSent, unlimited: component.unlimited,
		})
		component.amountSent = false
	}
	s.changedBoost = waiting
}

// attach records that a component attached a ball to its car or let go of it.
func (s *scan) attach(component *actor, id int32, attached bool) {
	if !attached {
		id = noActor
	}
	s.attachments = append(s.attachments, attachment{component, id, s.ball(id)})
}

// ball returns the visible ball with an ID, or nil if there is none.
func (s *scan) ball(id int32) *actor {
	if id != onlyBall {
		if ball := s.live[id]; ball != nil && ball.spawn.Kind == rocket.TrajectoryKindBall && !ball.hidden {
			return ball
		}
		return nil
	}
	var only *actor
	for _, ball := range s.live {
		if ball.spawn.Kind != rocket.TrajectoryKindBall || ball.hidden {
			continue
		}
		if only != nil {
			return nil
		}
		only = ball
	}
	return only
}

// reportCarries runs after each frame, because balls and cars can arrive later
// in a frame than the components that link to them.
func (s *scan) reportCarries(frame int) {
	for _, change := range s.attachments {
		delete(s.carrying, change.component)
		ball := change.ball
		if ball == nil {
			ball = s.ball(change.id)
		}
		if ball == nil || ball.hidden {
			continue
		}
		for other, held := range s.carrying {
			if held == ball {
				delete(s.carrying, other)
			}
		}
		s.carrying[change.component] = ball
	}
	s.attachments = s.attachments[:0]
	for component, ball := range s.carrying {
		if component.removed || ball.hidden {
			delete(s.carrying, component)
			continue
		}
		car := s.live[component.vehicle]
		if car == nil || car.hidden {
			continue
		}
		carries := s.carries[ball]
		if n := len(carries); n > 0 && carries[n-1].car == car && carries[n-1].end == frame-1 {
			carries[n-1].end = frame
		} else {
			s.carries[ball] = append(carries, carry{frame, frame, car})
		}
	}
}

// pickUp records that a car took a boost pad or that it came back. A pad is
// taken while its state has an instigator, which can be a car that is gone or
// none at all. Keyframes repeat the state of every pad, and so does a new actor
// for the same pad, which is not another change.
func (s *scan) pickUp(frame int, pad *actor, instigator *int32, state int) {
	if !strings.Contains(pad.object, "VehiclePickup_Boost") {
		return
	}
	next := pickupState{car: noActor, state: state}
	if instigator != nil {
		next.taken, next.car = true, *instigator
	}
	pad.sentPickup = true
	if last, ok := s.pads[pad.object]; ok && next == last {
		return
	}
	s.pads[pad.object] = next
	change := &padChange{frame: frame, pad: pad.object, driver: driver{id: noActor}, state: next, spawned: frame == pad.start}
	s.padChanges = append(s.padChanges, change)
	// The ID can belong to another actor once the car is gone.
	if car := s.live[next.car]; car != nil && car.spawn.Kind == rocket.TrajectoryKindCar {
		s.credit(change, car)
	} else if next.car >= 0 {
		s.carless = append(s.carless, change)
	}
}

// credit records the car that took a pad.
func (s *scan) credit(change *padChange, car *actor) {
	change.car = car
	s.openPickups = append(s.openPickups, change)
	s.link()
}

// endPadFrame brings back the pads whose new actors sent no state, which is how
// they start, and stops waiting for cars that did not spawn in the frame.
func (s *scan) endPadFrame(frame int) {
	for _, pad := range s.newPads {
		if last, ok := s.pads[pad.object]; ok && !pad.sentPickup && last.taken {
			s.pads[pad.object] = pickupState{car: noActor}
			s.padChanges = append(s.padChanges, &padChange{frame: frame, pad: pad.object, state: pickupState{car: noActor}, spawned: true})
		}
	}
	s.newPads, s.carless = s.newPads[:0], s.carless[:0]
}

// padPickups returns the changes of pads that are new. A pad that was already
// there does not come back. A pad can be taken again without coming back first,
// when the recording misses that, but not by the same pickup or by no car.
func (s *scan) padPickups() []*padChange {
	var changes []*padChange
	taken := make(map[string]*pickupState)
	for _, change := range s.padChanges {
		last := taken[change.pad]
		if change.state.taken && change.car == nil || !change.state.taken && last == nil || last != nil && *last == change.state {
			continue
		}
		taken[change.pad] = nil
		if change.state.taken {
			taken[change.pad] = &change.state
		}
		changes = append(changes, change)
	}
	return changes
}

// maxRefillDelay is how many frames after a pickup the new amount can arrive.
// An amount that rises during a boost can be one frame later, because only a
// pickup explains it.
const maxRefillDelay = 2

// markRefills finds the boost changes that come from pickups. The game does not
// send an amount that equals the last one it sent, so a pickup without a change
// during a boost usually restores that amount.
func (s *scan) markRefills() {
	var unsent []boostChange
	for _, pickup := range s.padPickups() {
		if !pickup.state.taken {
			continue
		}
		var before, release *boostChange
		sent := false
		for i := range s.boost {
			change := &s.boost[i]
			if change.car != pickup.car {
				continue
			}
			rises := change.sent && change.active && before != nil && change.amount > before.amount
			if delay := change.frame - pickup.frame; delay > maxRefillDelay+1 || delay > maxRefillDelay && !rises {
				break
			}
			if change.frame >= pickup.frame && (change.sent || change.lost) {
				change.refill, sent = !change.lost, true
				break
			}
			if change.frame <= pickup.frame {
				if change.frame == pickup.frame && before != nil && before.active && !change.active {
					release = change
				}
				before = change
			}
		}
		if !sent && release != nil {
			release.refill = true
		} else if !sent && before != nil && before.active {
			refill := *before
			refill.frame, refill.refill, refill.inferred = pickup.frame, true, true
			unsent = append(unsent, refill)
		}
	}
	s.boost = append(s.boost, unsent...)
	sort.SliceStable(s.boost, func(i, j int) bool { return s.boost[i].frame < s.boost[j].frame })
}

// endBoost records the last amount of the cars that are still boosting when the
// recording ends.
func (s *scan) endBoost(last int) {
	for _, component := range s.activeBoost {
		if component.boosting && s.latestBoost[component.driver] == component {
			s.boost = append(s.boost, boostChange{
				frame: last, player: component.driver, car: component.car, amount: *component.amount,
				active: true, unlimited: component.unlimited, drained: true,
			})
		}
	}
}

func (s *scan) changeBoost(component *actor) {
	if !component.boostChanged {
		component.boostChanged = true
		s.changedBoost = append(s.changedBoost, component)
	}
}

func (s *scan) update(frame int, id int32, current *actor, attribute string, value interface{}) {
	if field, ok := statFields[attribute]; ok {
		if number, ok := value.(int32); ok {
			s.stats[current] = append(s.stats[current], statChange{frame, field, int(number)})
		}
		return
	}
	if strings.HasPrefix(attribute, "TAGame.Car_TA:ReplicatedDemolish") {
		s.demolish(frame, id, current, attribute, value)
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
			if !current.isPlayer {
				s.players = append(s.players, current)
			}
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

	case "TAGame.CarComponent_Boost_TA:UnlimitedBoostRefCount":
		if count, ok := value.(int32); ok {
			current.unlimited = count > 0
		}
	case "TAGame.CarComponent_Boost_TA:bUnlimitedBoost":
		if unlimited, ok := value.(bool); ok {
			current.unlimited = unlimited
		}
	case "TAGame.VehiclePickup_TA:ReplicatedPickupData":
		if data, ok := value.(rocket.Pickup); ok {
			s.pickUp(frame, current, data.Instigator, 0)
		}
	case "TAGame.VehiclePickup_TA:NewReplicatedPickupData":
		if data, ok := value.(rocket.PickupNew); ok {
			s.pickUp(frame, current, data.Instigator, int(data.PickedUp))
		}

	case "TAGame.SpecialPickup_Football_TA:WeldedBall":
		if target, ok := value.(rocket.ActiveActor); ok {
			s.attach(current, target.ActorID, target.Active)
		}
	case "TAGame.SpecialPickup_Rugby_TA:bBallWelded":
		if welded, ok := value.(bool); ok {
			s.attach(current, onlyBall, welded)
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
	case "TAGame.GameEvent_TA:ReplicatedGameStateTimeRemaining":
		if number, ok := value.(int32); ok {
			if n := len(s.timer); n == 0 || s.timer[n-1].Number != int(number) {
				s.timer = append(s.timer, Countdown{frame, int(number)})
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
	component.amount, component.amountSent = &percent, true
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
func (s *scan) demolish(frame int, id int32, car *actor, attribute string, value interface{}) {
	var attacker, victim rocket.ActiveActor
	uncredited := attribute == "TAGame.Car_TA:ReplicatedDemolishGoalExplosion"
	switch demo := value.(type) {
	case rocket.Demolition:
		attacker, victim = demo.Attacker, demo.Victim
	case rocket.DemolitionExtended:
		attacker, victim = demo.Attacker, demo.Victim
		uncredited = demo.GoalExplosionOwner.Active
		if demo.SelfDemolish {
			// The game leaves the victim unset.
			uncredited, victim = true, rocket.ActiveActor{Active: true, ActorID: id}
		}
	case rocket.DemolitionFX:
		// The game can send the same demolition without the effect as well.
		value, attacker, victim = demo.Demolition, demo.Demolition.Attacker, demo.Demolition.Victim
	default:
		return
	}
	if !victim.Active || victim.ActorID != id || car.demo == value {
		return
	}
	car.demo = value
	car.hide(frame)
	if uncredited || !attacker.Active || attacker.ActorID == id {
		return
	}
	demo := &demolition{
		frame: frame, attackerID: attacker.ActorID, by: s.live[attacker.ActorID], of: car,
		attacker: driver{id: noActor}, victim: driver{id: noActor},
	}
	s.demos = append(s.demos, demo)
	s.openDemos = append(s.openDemos, demo)
	s.link()
}

// dropOpenDemos stops waiting for players who can no longer arrive, because
// their car was removed or did not spawn in the frame of the demolition.
func (s *scan) dropOpenDemos() {
	open := s.openDemos[:0]
	for _, demo := range s.openDemos {
		if demo.by != nil && (demo.attacker.player != nil || !demo.by.removed) &&
			(demo.victim.player != nil || !demo.of.removed) {
			open = append(open, demo)
		}
	}
	s.openDemos = open
}
