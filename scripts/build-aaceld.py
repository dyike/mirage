"""Build bundled native AAC-ELD decoders using Zig 0.14.1 (no application cgo).

Usage: python scripts/build-aaceld.py --zig /path/to/zig --source /path/to/fdk-aac-2.0.3
FDK source: https://github.com/mstorsjo/fdk-aac/releases/tag/v2.0.3
Archive SHA256: e25671cd96b10bad896aa42ab91a695a9e573395262baed4e4a2ff178d6a3a78
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import subprocess
import tempfile

parser = argparse.ArgumentParser()
parser.add_argument('--zig', required=True)
parser.add_argument('--source', required=True, type=Path)
parser.add_argument('--platform', choices=['windows_amd64','windows_arm64','linux_amd64','linux_arm64'], required=True)
args = parser.parse_args()
root = Path(__file__).resolve().parents[1]
dest = root / 'pkg/media/audio/internal/eldcodec'
libraries = ['libAACdec', 'libArithCoding', 'libDRCdec', 'libFDK', 'libMpegTPDec',
             'libPCMutils', 'libSACdec', 'libSBRdec', 'libSYS']
includes = [f'-I{p}' for p in sorted(args.source.glob('lib*/include'))]
osname, arch = args.platform.split('_')
target = {'amd64':'x86_64','arm64':'aarch64'}[arch] + '-' + ('windows-gnu' if osname == 'windows' else 'linux-gnu.2.17')
common = [args.zig, 'c++', '-target', target, '-O2', '-std=c++11', '-fPIC',
		  '-DSUPPRESS_BUILD_DATE_INFO',
          '-fno-exceptions', '-fno-rtti', '-ffunction-sections', '-fdata-sections', *includes]
sources = [p for name in libraries for p in sorted((args.source / name / 'src').glob('*.cpp'))]
with tempfile.TemporaryDirectory(prefix='mirage-aaceld-') as temp:
    objects = [Path(temp) / f'{i}.o' for i in range(len(sources))]
    def compile_one(pair):
        src, obj = pair
        subprocess.run([*common, '-c', str(src), '-o', str(obj)], check=True,
                       stdout=subprocess.DEVNULL)
    with ThreadPoolExecutor(max_workers=8) as pool:
        list(pool.map(compile_one, zip(sources, objects)))
    exports = ['aacDecoder_Open','aacDecoder_ConfigRaw','aacDecoder_Fill','aacDecoder_DecodeFrame','aacDecoder_GetStreamInfo','aacDecoder_Close']
    extra = []
    if osname == 'windows':
        definition = Path(temp) / 'exports.def'
        definition.write_text('EXPORTS\n' + '\n'.join(exports) + '\n')
        extra.append(str(definition))
    output = dest / f'fdk_{args.platform}.bin'
    subprocess.run([*common, '-shared', *map(str, objects), *extra,
                    '-Wl,--gc-sections', '-s', '-o', str(output)], check=True)
print(output)
