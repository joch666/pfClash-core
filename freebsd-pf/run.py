"""Run only inside a temporary test tree with FreeBSD 14.4 bootonly and QEMU."""
import hashlib, io, os, subprocess, tarfile, sys
from pathlib import Path
lab = Path('scratch')
iso = lab / 'native.iso'
if not iso.exists():
    boot = Path(sys.argv[1])
    data=bytearray(boot.read_bytes())
    assert hashlib.sha256(data).hexdigest()=='5a262316dd17badd83dba6355a259341479a5133cb29d54b2585cf20d46292c7'
    for filename,content in {
        'boot/loader.conf':b'console="comconsole"\nautoboot_delay="-1"\nboot_serial="YES"\n',
        'etc/rc': b'''#!/bin/sh
export PATH=/sbin:/bin:/usr/sbin:/usr/bin
mount -t tmpfs tmpfs /tmp
mount -t tmpfs tmpfs /var
mkdir -p /var/run /var/log /var/db /var/tmp
ldconfig /lib /usr/lib
cd /tmp
tar -xf /dev/vtbd0
touch /tmp/native-lab-only
sh /tmp/check.sh
echo GUEST_STATUS=$?
sync
halt -p
''',
    }.items():
        orig=subprocess.check_output(['tar','-xOf',boot,filename])
        off=data.index(orig)
        assert off%2048==0 and len(content)<=len(orig)
        data[off:off+len(orig)]=content.ljust(len(orig),b'\n')
    iso.write_bytes(data)
    del data
if '--prepare' in sys.argv: sys.exit(0)
disk=lab/'native.tar'
with tarfile.open(disk,'w') as t:
    for file,name in [(lab/'mihomo-pf','mihomo-pf'),(Path('check.sh'),'check.sh')]:
        raw=file.read_bytes()
        if name=='check.sh': raw=raw.replace(b'\r\n',b'\n')
        else: assert raw.startswith(b'\x7fELF')
        member=tarfile.TarInfo(name)
        member.mode=0o755
        member.size=len(raw)
        t.addfile(member,io.BytesIO(raw))
qemu=lab/'qemu'
log=Path('native.log')
with log.open('wb') as out:
    subprocess.run([os.getenv('QEMU',str(qemu/'qemu-system-x86_64.exe')),'-L',str(qemu/'share'),
        '-m','768','-accel','tcg','-cpu','max','-smp','2','-display','none','-serial','stdio',
        '-no-reboot','-nic','none','-monitor','none','-cdrom',str(iso),'-boot','d',
        '-drive',f'if=virtio,file={disk},format=raw,readonly=on'],stdout=out,stderr=subprocess.STDOUT,check=True,timeout=220)
text=log.read_text('utf-8',errors='replace')
print(text[-3200:])
for marker in ['TCP_OK','UDP_OK','SOURCE_REJECT_OK','GUEST_STATUS=0']:
    assert '\n'+marker+'\n' in text,marker
