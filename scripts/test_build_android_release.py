"""Reject native libraries which cannot run on 16 KB Android devices."""
import importlib.util
from pathlib import Path
import struct
import unittest

spec = importlib.util.spec_from_file_location("release", Path(__file__).with_name("build-android-release.py"))
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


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
