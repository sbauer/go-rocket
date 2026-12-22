'use strict';

// Arenas with the standard field, by the start of their lowercase file names.
const STANDARD_MAPS = [
  'arc_standard_', 'bb_', 'beach_', 'chn_stadium_', 'cs_', 'eurostadium_', 'farm_', 'ff_dusk_', 'fni_stadium_',
  'haunted_trainstation_', 'mall_day_', 'music_', 'neotokyo_standard_', 'outlaw_', 'paname_', 'park_', 'stadium_',
  'street_', 'trainstation_', 'uf_', 'underwater_', 'utopiastadium_', 'wasteland_grs_', 'wasteland_night_s_',
  'wasteland_s_', 'woods_',
];

// Sizes from the center in Unreal units. X is across the field, and Y along it.
const STANDARD_FIELD = { x: 4096, y: 5120, corner: 1152, goalX: 893, goalY: 6000, circle: 1000 };

function hasStandardField(map) {
  return STANDARD_MAPS.some((name) => map.toLowerCase().startsWith(name));
}

// viewSize returns how far the view reaches from the center: the standard field
// with room for name tags, or more in arenas where the action goes further.
function viewSize(timeline) {
  let { x, goalY: y } = STANDARD_FIELD;
  if (!hasStandardField(timeline.map)) {
    for (const { p } of timeline.tracks) {
      for (let i = 0; i < p.length; i += 3) {
        x = Math.max(x, Math.abs(p[i]));
        y = Math.max(y, Math.abs(p[i + 1]));
      }
    }
  }
  return { x: x * 1.1, y: y * 1.04 };
}

if (typeof module !== 'undefined') module.exports = { STANDARD_FIELD, hasStandardField, viewSize };
