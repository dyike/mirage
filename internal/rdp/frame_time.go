package rdp

import "time"

// MS-RDPEGFX 2.2.2.11 specifies a packed UTC time of day, not elapsed
// milliseconds. Zero means that the server supplied no timestamp.
func frameSourceTime(stamp uint32, now time.Time) time.Time {
	ms, sec, minute, hour := stamp&1023, stamp>>10&63, stamp>>16&63, stamp>>22
	if stamp == 0 || ms > 999 || sec > 59 || minute > 59 || hour > 23 {
		return time.Time{}
	}
	u := now.UTC()
	stampTime := time.Date(u.Year(), u.Month(), u.Day(), int(hour), int(minute), int(sec), int(ms)*1_000_000, time.UTC)
	if stampTime.Sub(now) > 12*time.Hour {
		stampTime = stampTime.Add(-24 * time.Hour)
	} else if now.Sub(stampTime) > 12*time.Hour {
		stampTime = stampTime.Add(24 * time.Hour)
	}
	return stampTime
}
