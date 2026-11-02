package nativefield

// Empty inactive fields retain Gio's placeholder; populated fields keep the
// same native font and baseline before, during and after editing.
func nativeFieldShowsText(focused, hasText bool) bool { return focused || hasText }
