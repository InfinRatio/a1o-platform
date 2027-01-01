import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
import unittest


CLI = Path(__file__).with_name("a1o-admin.py")


class AdminTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.data = self.root / "source"
        self.data.mkdir()
        with sqlite3.connect(self.data/"a1o-platform.db") as db:
            db.execute("create table fixture(value)")
            db.execute("insert into fixture values ('test')")
        (self.data/"attachments").mkdir()
        (self.data/"attachments"/"example.txt").write_text("private fixture")
        (self.data/".env").write_text("PRIVATE=never-copy")
        self.backup = self.root / "backup"
        self.restored = self.root / "restored"

    def run_cli(self,*args,ok=True):
        result=subprocess.run([sys.executable,str(CLI),*map(str,args)],capture_output=True,text=True)
        self.assertEqual(result.returncode == 0,ok,result.stdout+result.stderr)

    def test_roundtrip(self):
        args=("backup","--data-dir",self.data,"--output",self.backup)
        self.run_cli(*args,ok=False)
        self.assertFalse(self.backup.exists())
        self.run_cli(*args,"--offline")
        self.assertFalse((self.backup/"files"/".env").exists())
        self.assertEqual(os.stat(self.backup).st_mode & 0o777,0o700)
        self.run_cli("check",self.backup)
        self.run_cli(*args,"--offline",ok=False)
        self.run_cli("restore",self.backup,"--output",self.restored,ok=False)
        self.assertFalse(self.restored.exists())
        self.run_cli("restore",self.backup,"--output",self.restored,"--confirm-restore")
        self.assertEqual((self.restored/"attachments"/"example.txt").read_text(),"private fixture")
        with sqlite3.connect(self.restored/"a1o-platform.db") as db:
            self.assertEqual(db.execute("select value from fixture").fetchone()[0],"test")
        self.run_cli("restore",self.backup,"--output",self.restored,"--confirm-restore",ok=False)
        self.assertEqual((self.restored/"attachments"/"example.txt").read_text(),"private fixture")
        (self.backup/"files"/"attachments"/"example.txt").write_text("tampered")
        self.run_cli("check",self.backup,ok=False)

    def test_symlink_and_nested_destination_rejected(self):
        (self.data/"badlink").symlink_to(self.root/"missing")
        self.run_cli("backup","--data-dir",self.data,"--output",self.backup,"--offline",ok=False)
        (self.data/"badlink").unlink()
        self.run_cli("backup","--data-dir",self.data,"--output",self.data/"backup","--offline",ok=False)


if __name__ == "__main__":
    unittest.main()
