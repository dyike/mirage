package rdp

import "encoding/binary"

const gfxFrameAcknowledge = 0x000d

// appendFrameAcknowledgement encodes MS-RDPEGFX 2.2.2.13. pendingBytes is
// the size of encoded graphics messages buffered and not yet processed;
// it is NOT a count of decoded pictures waiting for the UI. Zero means
// QUEUE_DEPTH_UNAVAILABLE. The suspend sentinel is never emitted here.
func appendFrameAcknowledgement(dst []byte, frameID, totalFramesDecoded uint32, pendingBytes uint64) []byte {
	// 0xffffffff disables acknowledgements. Clamp measured backlogs below it.
	if pendingBytes > 0xfffffffe {
		pendingBytes = 0xfffffffe
	}
	dst = binary.LittleEndian.AppendUint16(dst, gfxFrameAcknowledge)
	dst = binary.LittleEndian.AppendUint16(dst, 0) // flags
	dst = binary.LittleEndian.AppendUint32(dst, 20)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(pendingBytes))
	dst = binary.LittleEndian.AppendUint32(dst, frameID)
	return binary.LittleEndian.AppendUint32(dst, totalFramesDecoded)
}
