"""Reject native libraries which cannot run on 16 KB Android devices."""
import importlib.util
from pathlib import Path
import struct
import tempfile
import unittest
import xml.etree.ElementTree as ET

spec = importlib.util.spec_from_file_location("release", Path(__file__).with_name("build-android-release.py"))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ManifestTests(unittest.TestCase):
    def test_background_session_service_is_private_and_has_network_permissions(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "AndroidManifest.xml"
            manifest.write_text('<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="com.dyike.mirage.preview"><application/></manifest>')
            release.configure_manifest(manifest, "1.2.3")
            release.configure_manifest(manifest, "1.2.3")
            root = ET.parse(manifest).getroot()
            service = root.find("application").findall("service")
            self.assertEqual(len(service), 1)
            self.assertEqual(service[0].get(release.ANDROID + "name"), "com.dyike.mirage.SessionService")
            self.assertEqual(service[0].get(release.ANDROID + "exported"), "false")
            self.assertEqual(service[0].get(release.ANDROID + "stopWithTask"), "true")
            self.assertEqual(service[0].get(release.ANDROID + "foregroundServiceType"), "connectedDevice")
            permissions = [p.get(release.ANDROID + "name") for p in root.findall("uses-permission")]
            self.assertEqual(len(permissions), len(set(permissions)))
            for permission in ("FOREGROUND_SERVICE", "FOREGROUND_SERVICE_CONNECTED_DEVICE", "CHANGE_NETWORK_STATE", "WAKE_LOCK"):
                self.assertIn("android.permission." + permission, permissions)

    def test_session_lifecycle_is_initialized_before_activity_launch(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "AndroidManifest.xml"
            manifest.write_text('<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="com.dyike.mirage.preview"><application/></manifest>')
            release.configure_manifest(manifest, "1.0")
            release.configure_manifest(manifest, "1.0")
            providers = ET.parse(manifest).getroot().find("application").findall("provider")
            initializers = [p for p in providers if p.get(release.ANDROID + "name") == "com.dyike.mirage.SessionService$Initializer"]
            self.assertEqual(len(initializers), 1)
            self.assertEqual(initializers[0].get(release.ANDROID + "authorities"), "com.dyike.mirage.preview.session-init")
            self.assertEqual(initializers[0].get(release.ANDROID + "exported"), "false")

    def test_clipboard_provider_is_private_and_uses_current_package_authority(self):
        for package in ["com.dyike.mirage", "com.dyike.mirage.preview"]:
            with self.subTest(package=package), tempfile.TemporaryDirectory() as directory:
                manifest = Path(directory) / "AndroidManifest.xml"
                manifest.write_text(f'<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="{package}"><application/></manifest>')
                release.configure_manifest(manifest, "1.2.3")
                release.configure_manifest(manifest, "1.2.3")
                application = ET.parse(manifest).getroot().find("application")
                providers = [p for p in application.findall("provider") if p.get(release.ANDROID + "name") == "com.dyike.mirage.ClipboardProvider"]
                self.assertEqual(len(providers), 1)
                provider = providers[0]
                self.assertEqual(provider.get(release.ANDROID + "name"), "com.dyike.mirage.ClipboardProvider")
                self.assertEqual(provider.get(release.ANDROID + "authorities"), package + ".clipboard")
                self.assertEqual(provider.get(release.ANDROID + "exported"), "false")
                self.assertEqual(provider.get(release.ANDROID + "grantUriPermissions"), "true")

    def test_density_change_keeps_gio_activity_and_existing_config_handlers(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "AndroidManifest.xml"
            manifest.write_text('''<manifest xmlns:android="http://schemas.android.com/apk/res/android">
                <application>
                    <activity android:name="org.gioui.GioActivity"
                        android:configChanges="screenSize|orientation|keyboardHidden"/>
                    <activity android:name="OtherActivity" android:configChanges="orientation"/>
                </application>
            </manifest>''')
            release.configure_manifest(manifest, "1.2.3")
            activities = ET.parse(manifest).getroot().find("application").findall("activity")
            gio = activities[0]
            changes = gio.get(release.ANDROID + "configChanges").split("|")
            # PiP entry and resize must not recreate the activity, so every
            # geometry handler the mode needs has to be declared.
            self.assertEqual(set(changes), {"screenSize", "smallestScreenSize", "screenLayout", "orientation", "keyboardHidden", "density"})
            self.assertEqual(len(changes), len(set(changes)), f"duplicate config handler: {changes}")
            self.assertEqual(gio.get(release.ANDROID + "supportsPictureInPicture"), "true")
            self.assertEqual(gio.get(release.ANDROID + "launchMode"), "singleTask")
            self.assertEqual(activities[1].get(release.ANDROID + "configChanges"), "orientation")

    def test_release_keeps_legacy_system_back_callback_on_api_36(self):
        with tempfile.TemporaryDirectory() as directory:
            manifest = Path(directory) / "AndroidManifest.xml"
            manifest.write_text('''<manifest xmlns:android="http://schemas.android.com/apk/res/android">
                <uses-permission android:name="android.permission.INTERNET"/>
                <application android:debuggable="true"><activity android:name="org.gioui.GioActivity"/></application>
            </manifest>''')
            release.configure_manifest(manifest, "1.2.3")
            root = ET.parse(manifest).getroot()
            application = root.find("application")
            self.assertEqual(application.get(release.ANDROID + "enableOnBackInvokedCallback"), "false")
            self.assertEqual(application.get(release.ANDROID + "debuggable"), "false")
            self.assertEqual(application.get(release.ANDROID + "allowBackup"), "false")
            self.assertEqual(root.get(release.ANDROID + "versionName"), "1.2.3")
            self.assertIsNotNone(root.find("uses-permission"))
            self.assertEqual(application.find("activity").get(release.ANDROID + "name"), "org.gioui.GioActivity")


class NativeAlignmentTests(unittest.TestCase):
    def elf(self, alignment=65536, offset=65536, address=65536):
        data = bytearray(128)
        data[:6] = b"\x7fELF\x02\x01"
        struct.pack_into("<Q", data, 32, 64)
        struct.pack_into("<HH", data, 54, 56, 1)
        struct.pack_into("<IIQQQQQQ", data, 64, 1, 5, offset, address, 0, 1024, 1024, alignment)
        return data

    def test_accepts_16kb_and_64kb_load_segments(self):
        for alignment in (16384, 65536):
            release.check_elf(self.elf(alignment))

    def test_rejects_4kb_load_segments(self):
        with self.assertRaisesRegex(RuntimeError, "16 KB"):
            release.check_elf(self.elf(alignment=4096))

    def test_rejects_incongruent_segment_despite_large_alignment(self):
        with self.assertRaisesRegex(RuntimeError, "16 KB"):
            release.check_elf(self.elf(address=69632))

    def test_rejects_wrong_binary_format(self):
        with self.assertRaisesRegex(RuntimeError, "ELF64"):
            release.check_elf(b"not an ELF file")

    def test_rejects_library_without_load_segments(self):
        data = self.elf()
        struct.pack_into("<H", data, 56, 0)
        with self.assertRaisesRegex(RuntimeError, "no LOAD"):
            release.check_elf(data)


if __name__ == "__main__":
    unittest.main()
