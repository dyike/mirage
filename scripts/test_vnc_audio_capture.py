import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("capture", Path(__file__).with_name("vnc-audio-capture.py"))
capture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(capture)


class MuteLeaseTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.muted = False
        self.live = {11: "a", 22: "b"}
        self.patch = patch.object(capture, "process_token", side_effect=self.live.get)
        self.patch.start()
        self.addCleanup(self.patch.stop)

    def command(self, action, sink, *value):
        self.assertEqual(sink, "speaker")
        if action == "get-sink-mute":
            return "Mute: " + ("yes" if self.muted else "no")
        self.assertEqual(action, "set-sink-mute")
        self.muted = value[0] == "1"
        return ""

    def lease(self, pid):
        lease = capture.MuteLease(self.directory.name, self.command)
        lease.owner, lease.token = str(pid), self.live[pid]
        return lease

    def test_last_client_restores_original_mute(self):
        a, b = self.lease(11), self.lease(22)
        a.change("speaker", True)
        b.change("speaker", True)
        a.change("speaker", False)
        self.assertTrue(self.muted)
        b.change("speaker", False)
        self.assertFalse(self.muted)

    def test_originally_muted_stays_muted(self):
        self.muted = True
        a = self.lease(11)
        a.change("speaker", True)
        a.change("speaker", False)
        self.assertTrue(self.muted)

    def test_explicit_local_unmute_is_preserved(self):
        self.muted = True
        a = self.lease(11)
        a.change("speaker", True)
        self.muted = False
        a.change("speaker", False)
        self.assertFalse(self.muted)

    def test_crashed_owner_does_not_change_saved_baseline(self):
        self.lease(11).change("speaker", True)
        del self.live[11]
        b = self.lease(22)
        b.change("speaker", True)
        b.change("speaker", False)
        self.assertFalse(self.muted)

    def test_reused_pid_is_not_a_live_lease(self):
        self.lease(11).change("speaker", True)
        self.live[11] = "reused"
        b = self.lease(22)
        b.change("speaker", True)
        b.change("speaker", False)
        self.assertFalse(self.muted)


if __name__ == "__main__":
    unittest.main()
