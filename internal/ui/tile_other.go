//go:build !ios

package ui

// tileSize is the side of one texture. Gio uploads only the changed area of
// a tile, so small tiles save little upload; each tile costs a draw call
// every frame, and Metal pads small textures heavily (a 258² tile takes
// 416 KB). 1024² keeps a 5K screen at 15 tiles while two distant changes in
// one tile still upload at most 4 MB.
const tileSize = 1024
