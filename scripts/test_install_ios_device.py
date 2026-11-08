import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location(
    "install_ios_device", Path(__file__).with_name("install-ios-device.py")
)
installer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(installer)

DEVICE = {"name": "Test iPhone", "udid": "test-udid", "state": "unavailable"}


def details(connection, *, legacy=False):
    record = {"connectionProperties": connection} if legacy else {
        "properties": {"connection": connection}
    }
    return subprocess.CompletedProcess([], 0, json.dumps({"result": record}), "")


class DeviceConnectionTests(unittest.TestCase):
    def test_xcode_27_physical_devices_without_reality_are_detected(self):
        def record(udid, **hardware):
            return {"properties": {
                "hardware": {"platform": "iOS", "deviceType": "iPhone", "udid": udid, **hardware},
                "connection": {"pairingState": "paired"},
                "state": {"name": udid},
            }}

        simulator = record("hidden-simulator")
        simulator["visibilityClass"] = "simulators"
        records = [record("phone"), record("ipad", deviceType="iPad"),
                   record("legacy", reality="physical"), record("sim", reality="simulated"),
                   record("unknown", deviceType="unknown"), simulator]
        response = subprocess.CompletedProcess([], 0, json.dumps({"result": {"devices": records}}), "")
        with patch.object(installer, "run", return_value=response):
            self.assertEqual({d["udid"] for d in installer.physical_devices()}, {"phone", "ipad", "legacy"})

    def test_probe_can_reconnect_a_device_listed_as_unavailable(self):
        with patch.object(installer, "run", return_value=details({"state": "connected"})) as run:
            installer.check_device_connection(DEVICE)
        self.assertIn("details", run.call_args.args[0])
        self.assertIn(DEVICE["udid"], run.call_args.args[0])

    def test_legacy_connected_device_is_supported(self):
        with patch.object(installer, "run", return_value=details({"tunnelState": "connected"}, legacy=True)):
            installer.check_device_connection(DEVICE)

    def test_offline_and_missing_connection_states_have_recovery_steps(self):
        for state in ["unavailable", "disconnected", None]:
            with self.subTest(state=state):
                connection = {"state": state} if state else {}
                with patch.object(installer, "run", return_value=details(connection)):
                    with self.assertRaisesRegex(installer.InstallError, "Unlock Test iPhone"):
                        installer.check_device_connection(DEVICE)

    def test_failed_probe_preserves_diagnostics_and_adds_recovery_steps(self):
        with patch.object(installer, "run", side_effect=installer.InstallError("connection timed out")):
            with self.assertRaises(installer.InstallError) as raised:
                installer.check_device_connection(DEVICE)
        self.assertIn("connection timed out", str(raised.exception))
        self.assertIn("USB", str(raised.exception))

    def test_malformed_device_details_fail(self):
        for output in ["not json", "{}", '{"result": null}']:
            with self.subTest(output=output):
                with patch.object(installer, "run", return_value=subprocess.CompletedProcess([], 0, output, "")):
                    with self.assertRaisesRegex(installer.InstallError, "unrecognized"):
                        installer.check_device_connection(DEVICE)

    def test_install_rechecks_connection_and_preserves_ipa_on_4016(self):
        with tempfile.TemporaryDirectory() as temporary:
            ipa = Path(temporary) / "mirage.ipa"
            ipa.touch()

            def command_result(command, **kwargs):
                if "details" in command:
                    return details({"state": "connected"})
                if command[0] == "ditto":
                    (Path(command[-1]) / "Payload" / "mirage.app").mkdir(parents=True)
                if "install" in command:
                    raise installer.InstallError("com.apple.dt.CoreDeviceError error 4016")
                return subprocess.CompletedProcess(command, 0, "", "")

            with patch.object(installer, "run", side_effect=command_result) as run:
                with self.assertRaises(installer.InstallError) as raised:
                    installer.install(ipa, DEVICE, "com.dyike.mirage", False)
            self.assertIn("details", run.call_args_list[0].args[0])
            self.assertIn("--skip-build", str(raised.exception))
            self.assertIn(str(ipa), str(raised.exception))
            self.assertTrue(ipa.is_file())

    def test_connection_failure_stops_before_unpacking_or_installing(self):
        with tempfile.TemporaryDirectory() as temporary:
            ipa = Path(temporary) / "mirage.ipa"
            ipa.touch()
            with patch.object(installer, "run", return_value=details({"state": "unavailable"})) as run:
                with self.assertRaises(installer.InstallError):
                    installer.install(ipa, DEVICE, "com.dyike.mirage", False)
            self.assertEqual(run.call_count, 1)


class SigningAccessTests(unittest.TestCase):
    def test_signing_failure_stops_before_build(self):
        identity = {"name": "Apple Development: Test", "sha1": "ABC"}
        with patch.object(installer, "run", side_effect=installer.InstallError("errSecInternalComponent")) as run:
            with self.assertRaisesRegex(installer.InstallError, "unlock-keychain"):
                installer.build(Path.cwd(), Path("dist"), identity, Path("profile"))
        self.assertEqual(run.call_count, 1)
        self.assertEqual(run.call_args.args[0][0], "/usr/bin/codesign")
        self.assertIn("ABC", run.call_args.args[0])


if __name__ == "__main__":
    unittest.main()
