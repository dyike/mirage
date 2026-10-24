//go:build !ios

package audio

func acquireOutput() (func(), error) { return nil, nil }

func CurrentOutput() OutputStatus {
	return OutputStatus{Error: "AVAudioSession output diagnostics are iOS-only"}
}
