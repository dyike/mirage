package ui

// tileSize is smaller on iOS: on an iPad Pro (A12X) showing a 5K screen,
// CPU grew with the tile side, 50% at 256², 59% at 512² and 65% at 1024²,
// while the Mac got cheaper with larger tiles. See tile_other.go.
const tileSize = 256
