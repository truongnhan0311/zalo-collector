#!/usr/bin/env python3
"""Thử phá mã: gài từng lỗi, chạy test của gói đó, mong đợi test FAIL (không phải lỗi biên dịch).

Chạy: python3 scripts/mutate.py   (từ gốc repo)
- Chạy LẦN GỐC trước và phải qua.
- Có một lần phá đối chứng gây lỗi biên dịch thật để chắc bộ nhận diện đúng.
- Khôi phục file sau mỗi lần phá; cuối cùng so toàn bộ cây với bản lưu.
"""
import filecmp
import os
import shutil
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# (tên, file, chuỗi cũ, chuỗi mới, gói test, kết quả mong đợi: "fail" hoặc "build")
MUTATIONS = [
    ("control: compile error", "internal/store/store.go", "func EscapeLike(s string) string {",
     "func EscapeLike(s string) string { undefinedSymbol()", "./internal/store", "build"),
    ("store: duplicate overwrites", "internal/store/store.go", "ON CONFLICT (group_id, msg_id) DO NOTHING",
     "ON CONFLICT (group_id, msg_id) DO UPDATE SET text = excluded.text", "./internal/store", "fail"),
    ("store: LIKE not escaped", "internal/store/store.go", '"%"+EscapeLike(f.Query)+"%"',
     '"%"+f.Query+"%"', "./internal/store", "fail"),
    ("store: before is <=", "internal/store/store.go", '"sent_at_ms < ?"', '"sent_at_ms <= ?"',
     "./internal/store", "fail"),
    ("server: auth bypass", "internal/server/server.go",
     'if s.Token == "" || subtle.ConstantTimeCompare(got, want) != 1 {',
     'if s.Token == "" && subtle.ConstantTimeCompare(got, want) != 1 {', "./internal/server", "fail"),
    ("server: no validation", "internal/server/server.go", "if err := batch[i].Validate(); err != nil {",
     "if err := batch[i].Validate(); err != nil && false {", "./internal/server", "fail"),
    ("sender: 401 treated as rejected", "internal/sender/sender.go",
     "case c == http.StatusUnauthorized, c == http.StatusRequestTimeout",
     "case c == http.StatusRequestTimeout", "./internal/sender", "fail"),
    ("sender: never back to batch mode", "internal/sender/sender.go",
     "if singles--; singles == 0 {", "if singles--; false {", "./internal/sender", "fail"),
    ("sender: dead whole batch", "internal/sender/sender.go", "if len(items) > 1 {", "if false {",
     "./internal/sender", "fail"),
    ("queue: ack keeps files", "internal/queue/queue.go",
     "os.Remove(filepath.Join(q.dir, n))",
     "func() error { _ = filepath.Join(q.dir, n); return nil }()", "./internal/queue", "fail"),
    ("queue: unsorted", "internal/queue/queue.go", "sort.Strings(names)", "sort.Sort(sort.Reverse(sort.StringSlice(names)))",
     "./internal/queue", "fail"),
    ("normalize: local time", "internal/normalize/normalize.go", "SentAt:     time.UnixMilli(ms).UTC(),",
     "SentAt:     time.UnixMilli(ms),", "./internal/normalize", "fail"),
    ("normalize: drop Other content", "internal/normalize/normalize.go", "case c.Other != nil:",
     "case c.Other != nil && false:", "./internal/normalize", "fail"),
    ("source: host-only cookies", "internal/source/zalo.go", 'Domain: "zalo.me", Path: "/"',
     'Path: "/"', "./internal/source", "fail"),
    ("source: allowlist ignored", "internal/source/zalo.go", "if len(z.Allow) > 0 && !z.Allow[gm.ThreadID()] {",
     "if false {", "./internal/source", "fail"),
    ("source: session world-readable", "internal/source/zalo.go", "os.WriteFile(tmp, b, 0o600)",
     "os.WriteFile(tmp, b, 0o644)", "./internal/source", "fail"),
    ("source: no safe transport", "internal/source/transport.go", "Transport: noErrTransport{base}",
     "Transport: base", "./internal/source", "fail"),
    ("source: guard does not recover", "internal/source/zalo.go", "if r := recover(); r != nil {",
     "if r := any(nil); r != nil {", "./internal/source", "fail"),
    ("config: .env overrides env", "internal/config/config.go", "if _, exists := os.LookupEnv(k); !exists {",
     "if true {", "./internal/config", "fail"),
]


def run_tests(pkg):
    env = dict(os.environ, TZ="Asia/Ho_Chi_Minh")
    p = subprocess.run(["timeout", "120", "go", "test", "-count=1", pkg], cwd=ROOT, env=env,
                       capture_output=True, text=True)
    out = p.stdout + p.stderr
    if "[build failed]" in out or "[setup failed]" in out:
        return "build", out
    if p.returncode == 0:
        return "pass", out
    if p.returncode == 124:
        return "timeout", out
    return "fail", out


def main():
    backup = tempfile.mkdtemp(prefix="mutate-backup-")
    shutil.copytree(os.path.join(ROOT, "internal"), os.path.join(backup, "internal"))
    ok = True
    try:
        status, out = run_tests("./...")
        print(f"baseline: {status}")
        if status != "pass":
            print(out)
            return 1
        for name, rel, old, new, pkg, want in MUTATIONS:
            path = os.path.join(ROOT, rel)
            src = open(path, encoding="utf-8").read()
            if src.count(old) != 1:
                print(f"SETUP ERROR {name}: pattern found {src.count(old)} times")
                ok = False
                continue
            open(path, "w", encoding="utf-8").write(src.replace(old, new))
            try:
                got, out = run_tests(pkg)
            finally:
                open(path, "w", encoding="utf-8").write(src)
            verdict = "caught" if got == want else "MISSED"
            if got != want:
                ok = False
            print(f"{verdict:7} {name}: got {got}, want {want}")
    finally:
        cmp = filecmp.dircmp(os.path.join(ROOT, "internal"), os.path.join(backup, "internal"))
        diffs = []

        def walk(c):
            diffs.extend(c.diff_files + c.left_only + c.right_only)
            for sub in c.subdirs.values():
                walk(sub)
        walk(cmp)
        print("restore check:", "clean" if not diffs else f"DIFFERS {diffs}")
        if diffs:
            ok = False
        shutil.rmtree(backup)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
