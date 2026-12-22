// Package rocket provides typed models and analysis for Rocket League replay
// files.
//
// Use package github.com/sbauer/go-rocket/parsers to parse a replay file, byte
// slice, or io.Reader into a *Replay. From a parsed *Replay, call MatchData to
// read typed header metadata, scores, goals, highlights, and player stats, or
// enable network decoding and call Trajectories (or package
// github.com/sbauer/go-rocket/timeline) for car and ball movement data.
package rocket
