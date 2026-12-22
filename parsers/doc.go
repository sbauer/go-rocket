// Package parsers reads Rocket League .replay files into rocket.Replay values.
//
// Most callers should use ParseFile, ParseBytes, or ParseReader with
// ParseOptions. Network frame decoding is disabled by default and can be
// enabled via ParseOptions{DecodeNetwork: true} or run separately on an
// already-parsed replay with DecodeNetwork or DecodeNetworkWithOptions.
package parsers
