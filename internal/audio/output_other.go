//go:build !ios

package audio

func CurrentOutput() OutputStatus {
	return OutputStatus{Error: "AVAudioSession output diagnostics are iOS-only"}
}
