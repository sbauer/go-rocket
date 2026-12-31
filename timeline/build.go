package timeline

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	rocket "github.com/sbauer/go-rocket"
)

// ErrNoMovement reports that a replay has no cars or balls to show.
var ErrNoMovement = errors.New("replay contains no movement data")

// Build creates the timeline of a replay parsed with network decoding.
func Build(replay *rocket.Replay) (*Timeline, error) {
	trajectories, err := replay.Trajectories()
	if err != nil {
		return nil, fmt.Errorf("trajectories: %w", err)
	}
	if len(trajectories) == 0 {
		return nil, ErrNoMovement
	}
	match, err := replay.MatchData()
	if err != nil {
		return nil, fmt.Errorf("match data: %w", err)
	}

	clock := newFrameClock(replay.Frames)
	s := scanFrames(replay)
	timeline := &Timeline{
		Version: Version, Map: match.MapName, Duration: clock.ms(len(replay.Frames) - 1),
		Players: []Player{}, Tracks: []Track{}, Boost: []Boost{}, Stats: []Stats{},
		Goals: []Goal{}, Demos: []Demo{}, Cuts: append([]Cut{}, clock.cuts...), Pads: []Pad{}, Pickups: []Pickup{},
		Clock: append([]Clock{}, s.clock...), Countdown: append([]Countdown{}, s.countdown...),
		Phases: append([]Phase{}, s.phases...),
	}
	for i := range timeline.Clock {
		timeline.Clock[i].Time = clock.ms(timeline.Clock[i].Time)
	}
	for i := range timeline.Countdown {
		timeline.Countdown[i].Time = clock.ms(timeline.Countdown[i].Time)
	}
	if len(timeline.Countdown) == 0 {
		timeline.Countdown = countDown(s.timer, clock)
	}
	for i := range timeline.Phases {
		timeline.Phases[i].Time = clock.ms(timeline.Phases[i].Time)
	}

	carriers := make(map[*actor]movement)
	for _, carries := range s.carries {
		for _, carry := range carries {
			carriers[carry.car] = movement{}
		}
	}
	for _, trajectory := range trajectories {
		current := s.tracked[trajectoryKey{trajectory.ActorID, trajectory.Instance}]
		if _, ok := carriers[current]; ok {
			moved := movement{samples: trajectory.Samples}
			for _, track := range buildTracks(trajectory, nil, current.end, clock) {
				moved.times = append(moved.times, track.Times...)
			}
			carriers[current] = moved
		}
	}
	players := newRoster(timeline)
	for _, trajectory := range trajectories {
		current := s.tracked[trajectoryKey{trajectory.ActorID, trajectory.Instance}]
		if current == nil {
			return nil, fmt.Errorf("actor %d instance %d has no lifetime", trajectory.ActorID, trajectory.Instance)
		}
		var carried map[int]int
		trajectory.Samples, carried = addCarries(trajectory.Samples, s.carries[current], carriers, clock)
		tracks := buildTracks(trajectory, carried, current.end, clock)
		if len(tracks) == 0 {
			continue
		}
		var player, team *int
		if trajectory.Team != nil {
			number := int(*trajectory.Team)
			team = &number
		}
		if driver := s.drivers[current]; driver != nil {
			index := players.add(driver, team)
			player = &index
		}
		for _, track := range tracks {
			track.Player, track.Team = player, team
			timeline.Tracks = append(timeline.Tracks, track)
		}
	}
	if len(timeline.Tracks) == 0 {
		return nil, ErrNoMovement
	}

	timeline.Boost = buildBoost(s.boost, players, clock)
	for _, demo := range s.demos {
		if demo.attacker.player == nil || demo.victim.player == nil {
			continue
		}
		attacker, ok1 := players.find(demo.attacker.player)
		victim, ok2 := players.find(demo.victim.player)
		if ok1 && ok2 {
			timeline.Demos = append(timeline.Demos, Demo{clock.ms(demo.frame), attacker, victim})
		}
	}
	timeline.Pads, timeline.Pickups = buildPads(s, trajectories, players, clock)
	timeline.Stats = buildStats(s, players, clock)
	timeline.Goals, timeline.Score = buildScore(match, s.scores, timeline.Players, clock)
	return timeline, nil
}

// roster assigns player indexes. Someone who leaves and rejoins has several
// player actors but keeps one index.
type roster struct {
	timeline *Timeline
	byActor  map[*actor]int
	byID     map[string]int
}

func newRoster(timeline *Timeline) *roster {
	return &roster{timeline, make(map[*actor]int), make(map[string]int)}
}

func (r *roster) add(player *actor, team *int) int {
	index, ok := r.find(player)
	if !ok {
		index = len(r.timeline.Players)
		r.timeline.Players = append(r.timeline.Players, Player{})
		if key := identity(player); key != "" {
			r.byID[key] = index
		}
	}
	r.byActor[player] = index
	r.timeline.Players[index].Name = player.name
	if team != nil {
		r.timeline.Players[index].Team = team
	}
	return index
}

func (r *roster) find(player *actor) (int, bool) {
	if index, ok := r.byActor[player]; ok {
		return index, true
	}
	index, ok := r.byID[identity(player)]
	return index, ok
}

// identity returns a key for a player's platform account, or an empty string
// for bots and others without one.
func identity(player *actor) string {
	id := player.uniqueID
	if id == nil || id.SystemID == 0 {
		return ""
	}
	return fmt.Sprintf("%d/%v/%d", id.SystemID, id.RemoteID, id.LocalID)
}

// movement holds the samples of a car and the playback times of those that are
// in its tracks, in milliseconds.
type movement struct {
	samples []rocket.PositionSample
	times   []int
}

// moves reports whether a car leaves the place of a sample before the next one
// in the same track.
func (m movement) moves(i int, clock *frameClock) bool {
	if i+1 == len(m.times) || clock.segments[m.samples[i].Frame] != clock.segments[m.samples[i+1].Frame] {
		return false
	}
	velocity := m.samples[i].LinearVelocity
	return velocity != nil && *velocity != (rocket.Vector3f{})
}

// splitCarries splits carries at cuts, as tracks are.
func splitCarries(carries []carry, clock *frameClock) []carry {
	var parts []carry
	for _, whole := range carries {
		for start := whole.start; start <= whole.end; {
			end := clock.segmentEnd(start)
			if end > whole.end {
				end = whole.end
			}
			parts = append(parts, carry{start, end, whole.car})
			start = end + 1
		}
	}
	return parts
}

// addCarries moves a ball along with the cars that carry it. The game sends no
// positions for the ball then. It also returns the times of the added samples by
// frame, which are those of the car so that both move as one. If the times of
// two cars overlap, the ball stays with the first one for as long as it can.
//
// A car can have its last sample before it gets the ball, such as when it stands
// still. The ball then gets that sample too.
func addCarries(ball []rocket.PositionSample, carries []carry, carriers map[*actor]movement, clock *frameClock) ([]rocket.PositionSample, map[int]int) {
	if len(carries) == 0 {
		return ball, nil
	}
	carried := make(map[int]int)
	sent := make(map[int]bool)
	for _, sample := range ball {
		sent[sample.Frame] = true
	}
	merged := append([]rocket.PositionSample{}, ball...)
	last := 0
	for _, carry := range splitCarries(carries, clock) {
		car := carriers[carry.car]
		var kept []rocket.PositionSample
		before := -1 // The last sample in the same track before those that are kept.
		for i, at := range car.times {
			sample := car.samples[i]
			if sample.Frame > carry.end {
				break
			}
			if sample.Frame >= carry.start && !sent[sample.Frame] && at >= last {
				kept = append(kept, sample)
				carried[sample.Frame] = at
			} else if len(kept) == 0 && clock.segments[sample.Frame] == clock.segments[carry.start] {
				before = i
			}
		}

		start := carry.start
		for start < carry.end && sent[start] {
			start++
		}
		free := !sent[start] && (len(kept) == 0 || kept[0].Frame > start)
		if free && before >= 0 {
			at, from := car.times[before], clock.ms(start)
			if from < last {
				from = last
			}
			reached := at >= from
			if !reached && !car.moves(before, clock) {
				at, reached = from, true
			}
			if reached && (len(kept) == 0 || at < carried[kept[0].Frame]) {
				held := car.samples[before]
				held.Frame = start
				carried[start] = at
				kept = append(kept, held)
			}
		}
		for _, sample := range kept {
			if at := carried[sample.Frame]; at > last {
				last = at
			}
		}
		merged = append(merged, kept...)
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].Frame < merged[j].Frame })
	return merged, carried
}

// buildTracks splits a trajectory at cuts and quantizes it. Samples after the
// end frame belong to a car or ball that is no longer visible. Carried holds the
// known times of samples by frame.
func buildTracks(trajectory rocket.ActorTrajectory, carried map[int]int, end int, clock *frameClock) []Track {
	var tracks []Track
	samples := trajectory.Samples
	for len(samples) > 0 && samples[len(samples)-1].Frame > end {
		samples = samples[:len(samples)-1]
	}
	for len(samples) > 0 {
		segment, count := clock.segments[samples[0].Frame], 1
		for count < len(samples) && clock.segments[samples[count].Frame] == segment {
			count++
		}
		lastFrame := clock.segmentEnd(samples[0].Frame)
		if end < lastFrame {
			lastFrame = end
		}
		tracks = append(tracks, buildTrack(string(trajectory.Kind), samples[:count], carried, lastFrame, clock))
		samples = samples[count:]
	}
	return tracks
}

func buildTrack(kind string, samples []rocket.PositionSample, carried map[int]int, lastFrame int, clock *frameClock) Track {
	track := Track{Kind: kind, End: clock.ms(lastFrame), Times: sampleTimes(samples, carried, clock, lastFrame)}
	for i, sample := range samples {
		var velocity rocket.Vector3f
		if sample.LinearVelocity != nil {
			velocity = *sample.LinearVelocity
		}
		rotation := rocket.Quaternion{W: 1}
		// Spawn positions have no usable rotation, so use the next known one.
		for _, later := range samples[i:] {
			if later.Rotation != nil {
				rotation = *later.Rotation
				break
			}
		}
		track.Positions = append(track.Positions,
			round(sample.Position.X), round(sample.Position.Y), round(sample.Position.Z))
		track.Velocities = append(track.Velocities, round(velocity.X), round(velocity.Y), round(velocity.Z))
		track.Rotations = append(track.Rotations,
			round(rotation.X*RotationScale), round(rotation.Y*RotationScale),
			round(rotation.Z*RotationScale), round(rotation.W*RotationScale))
	}
	return track
}

func round(value float32) int {
	return int(math.Round(float64(value)))
}

// countDown fills in the numbers of older recordings, which have only the first
// and last of each countdown.
func countDown(timer []Countdown, clock *frameClock) []Countdown {
	numbers := []Countdown{}
	for i, start := range timer {
		from, until := clock.ms(start.Time), clock.ms(len(clock.times)-1)
		if i+1 < len(timer) {
			until = clock.ms(timer[i+1].Time)
		}
		numbers = append(numbers, Countdown{from, start.Number})
		for number := start.Number - 1; number > 0; number-- {
			at := from + (start.Number-number)*1000
			if at >= until {
				break
			}
			numbers = append(numbers, Countdown{at, number})
		}
	}
	return numbers
}

// boostPerSecond is how much boost a car uses. Recordings agree on it closely.
const boostPerSecond = 100.0 / 3

// drain returns what is left of a player's boost after boosting until a time.
func drain(from Boost, until int) float64 {
	return math.Max(0, from.Amount-float64(until-from.Time)/1000*boostPerSecond)
}

// refilled reports whether an inferred refill fits the amount at the end of the
// boost at least as well as boosting on without it.
func refilled(without, with Boost, car *actor, later []boostChange, clock *frameClock) bool {
	for _, change := range later {
		if change.car != car || change.inferred || change.active && change.amount == with.Amount && !change.refill {
			continue // Of another car, or a repeated state.
		}
		if change.active || change.lost {
			return true // The amount does not tell.
		}
		end := clock.ms(change.frame)
		return math.Abs(change.amount-drain(with, end)) <= math.Abs(change.amount-drain(without, end))
	}
	return true
}

func buildBoost(changes []boostChange, players *roster, clock *frameClock) []Boost {
	boosts := []Boost{}
	last := make(map[int]Boost)
	for i, change := range changes {
		player, ok := players.find(change.player)
		if !ok {
			continue
		}
		next := Boost{clock.ms(change.frame), player, change.amount, change.active}
		previous, ok := last[player]
		left := previous.Amount
		if previous.Active && !change.unlimited {
			left = math.Round(drain(previous, next.Time)*10) / 10
		}
		if change.inferred && !refilled(previous, next, change.car, changes[i+1:], clock) {
			continue
		}
		if ok && change.drained {
			next.Amount = left
		}
		next.Amount = math.Round(next.Amount*10) / 10
		if ok && previous.Active && change.refill && left < next.Amount {
			boosts = append(boosts, Boost{next.Time, player, left, true})
		} else if ok && previous.Amount == next.Amount && previous.Active == next.Active {
			continue
		}
		last[player] = next
		boosts = append(boosts, next)
	}
	return boosts
}

// buildPads returns the boost pads whose place is known from the cars that
// took them, and their changes. A pad that was already there does not come
// back. A pad can be taken again without coming back first, when the recording
// misses that, but not by the same pickup or by no car.
//
// A new actor for a pad can start with an old state. It can be taken by a car
// that has moved on since, so such states tell where the pad is only if no
// others do. After a goal replay, a pad can also be taken by no car, even if it
// is back, which the next state corrects.
func buildPads(s *scan, trajectories []rocket.ActorTrajectory, players *roster, clock *frameClock) ([]Pad, []Pickup) {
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

	samples := make(map[*actor][]rocket.PositionSample)
	for _, trajectory := range trajectories {
		if car := s.tracked[trajectoryKey{trajectory.ActorID, trajectory.Instance}]; car != nil {
			samples[car] = trajectory.Samples
		}
	}
	type sum struct {
		x, y, z float64
		count   int
		spawned bool // Only from states that came with a new actor.
	}
	sums := make(map[string]*sum)
	var names []string
	for _, change := range changes {
		if change.car == nil {
			continue
		}
		at, ok := positionAt(samples[change.car], change.frame)
		if !ok {
			continue
		}
		total := sums[change.pad]
		if total == nil {
			total = &sum{spawned: true}
			sums[change.pad] = total
			names = append(names, change.pad)
		}
		if total.spawned && !change.spawned {
			*total = sum{}
		} else if !total.spawned && change.spawned {
			continue
		}
		total.x, total.y, total.z = total.x+float64(at.X), total.y+float64(at.Y), total.z+float64(at.Z)
		total.count++
	}

	pads, pickups := []Pad{}, []Pickup{}
	index := make(map[string]int)
	for _, name := range names {
		total, count := sums[name], float64(sums[name].count)
		index[name] = len(pads)
		pads = append(pads, Pad{name[strings.LastIndex(name, ".")+1:], []int{
			int(math.Round(total.x / count)), int(math.Round(total.y / count)), int(math.Round(total.z / count)),
		}})
	}
	for _, change := range changes {
		pad, ok := index[change.pad]
		if !ok {
			continue
		}
		pickup := Pickup{Time: clock.ms(change.frame), Pad: pad, Taken: change.state.taken}
		if change.driver.player != nil {
			if player, ok := players.find(change.driver.player); ok {
				pickup.Player = &player
			}
		}
		pickups = append(pickups, pickup)
	}
	return pads, pickups
}

// positionAt returns where a car was at a frame: its last sample until then.
func positionAt(samples []rocket.PositionSample, frame int) (rocket.Vector3f, bool) {
	i := sort.Search(len(samples), func(i int) bool { return samples[i].Frame > frame })
	if i == 0 {
		return rocket.Vector3f{}, false
	}
	return samples[i-1].Position, true
}

// buildStats returns each player's scoreboard lines. When someone rejoins, the
// game starts a new line and can keep repeating the old one, so only the newest
// line counts. It starts at zero, which the game does not send.
func buildStats(s *scan, players *roster, clock *frameClock) []Stats {
	lines := make(map[int][]*actor)
	for _, player := range s.players {
		if index, ok := players.find(player); ok {
			lines[index] = append(lines[index], player)
		}
	}
	stats := []Stats{}
	for player, actors := range lines {
		sort.Slice(actors, func(i, j int) bool { return actors[i].start < actors[j].start })
		var reported [5]int
		for i, line := range actors {
			changes := append([]statChange{{frame: line.start}}, s.stats[line]...)
			if i+1 < len(actors) {
				replaced := actors[i+1].start
				changes = changes[:sort.Search(len(changes), func(j int) bool { return changes[j].frame >= replaced })]
			}
			var values [5]int
			for j, change := range changes {
				values[change.field] = change.value
				if j+1 < len(changes) && changes[j+1].frame == change.frame || values == reported {
					continue
				}
				reported = values
				stats = append(stats, Stats{
					Time: clock.ms(change.frame), Player: player,
					Score: values[0], Goals: values[1], Assists: values[2], Saves: values[3], Shots: values[4],
				})
			}
		}
	}
	sort.SliceStable(stats, func(i, j int) bool {
		if stats[i].Time != stats[j].Time {
			return stats[i].Time < stats[j].Time
		}
		return stats[i].Player < stats[j].Player
	})
	return stats
}

// maxGoalFrameError is how far a goal in the replay header can be from the
// matching score change in the frames.
const maxGoalFrameError = 5

// buildScore combines the goals in the replay header with the score changes in
// its frames. A goal on the last frame can be missing from the frames.
func buildScore(match rocket.MatchData, changes []teamScore, players []Player, clock *frameClock) ([]Goal, []Score) {
	last := len(clock.times) - 1
	goals, scores := []Goal{}, []Score{{}}
	var totals [2]int
	set := func(frame, team, score int) {
		if totals[team] == score {
			return
		}
		totals[team] = score
		next := Score{clock.ms(frame), totals[0], totals[1]}
		if n := len(scores) - 1; scores[n].Time == next.Time {
			scores[n] = next
		} else {
			scores = append(scores, next)
		}
	}

	var scored []teamScore
	for _, change := range changes {
		if change.score > totals[change.team] {
			scored = append(scored, change)
		}
		set(change.frame, change.team, change.score)
	}
	for _, final := range []struct {
		team  int
		score *int32
	}{{0, match.Team0Score}, {1, match.Team1Score}} {
		if final.score != nil && int(*final.score) > totals[final.team] {
			set(last, final.team, int(*final.score))
		}
	}

	for _, goal := range match.Goals {
		if goal.PlayerTeam < 0 || goal.PlayerTeam > 1 {
			continue
		}
		frame, team := int(goal.Frame), int(goal.PlayerTeam)
		for _, change := range scored {
			if difference := change.frame - frame; change.team == team &&
				difference >= -maxGoalFrameError && difference <= maxGoalFrameError {
				frame = change.frame
				break
			}
		}
		if frame > last {
			frame = last
		}
		if frame < 0 {
			frame = 0
		}
		goals = append(goals, Goal{clock.ms(frame), team, goal.PlayerName, scorer(players, goal.PlayerName, team)})
	}
	if len(match.Goals) == 0 {
		for _, change := range scored {
			goals = append(goals, Goal{Time: clock.ms(change.frame), Team: change.team})
		}
	}
	sort.SliceStable(goals, func(i, j int) bool { return goals[i].Time < goals[j].Time })
	return goals, scores
}

// scorer finds a player by name and team, or returns nil if that is ambiguous.
func scorer(players []Player, name string, team int) *int {
	var found *int
	for i, player := range players {
		if player.Name != name || player.Team == nil || *player.Team != team {
			continue
		}
		if found != nil {
			return nil
		}
		index := i
		found = &index
	}
	return found
}
