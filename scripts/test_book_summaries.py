import io
import sqlite3
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import book_summaries as summaries


class SummaryTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.database = self.root / "book.sqlite"
        self.db = sqlite3.connect(self.database)
        self.addCleanup(self.db.close)
        self.db.executescript("""
            CREATE TABLE book(id INTEGER PRIMARY KEY, title, author_id, summary, summary_format, deleted_at);
            INSERT INTO book VALUES (1,'长篇',1,NULL,'markdown',NULL), (2,'短篇',2,'　 ','text',NULL),
                                    (3,'已有',3,'原简介','text',NULL), (4,'删除',4,'','text',1);
            CREATE TABLE volume(id INTEGER PRIMARY KEY, book_id, sort_order, deleted_at);
            INSERT INTO volume VALUES (1,1,0,NULL), (2,1,1,NULL), (3,1,2,1);
            CREATE TABLE chapter(id INTEGER PRIMARY KEY, book_id, volume_id, title, deleted_at);
            INSERT INTO chapter VALUES (1,1,1,'后',NULL), (2,1,2,'先',NULL), (3,1,3,'已删卷',NULL),
                                       (4,1,2,'已删章',1), (5,2,0,'单章',NULL);
            CREATE TABLE content(chapter_id INTEGER PRIMARY KEY, txt);
        """)
        self.db.executemany("INSERT INTO content VALUES (?,?)",
                            [(1, "乙" * 1000000), (2, "甲" * 3000), (3, "丙" * 10000),
                             (4, "丁" * 10000), (5, "戊" * 8000)])
        self.db.commit()
        self.folder = self.root / "summary-drafts"
        self.summary = "".join(f"这是第{i}句简介。" for i in range(14))

    def cli(self, *args, confirm="no"):
        with patch("sys.argv", ["book_summaries.py", str(self.database), *args]), \
                patch("builtins.input", return_value=confirm), \
                patch("sys.stdout", io.StringIO()), patch("sys.stderr", io.StringIO()):
            return summaries.main()

    def row(self, key=1):
        return self.db.execute("SELECT summary, summary_format FROM book WHERE id=?", (key,)).fetchone()

    def test_sampling(self):
        text, ids = summaries.sample(self.db, 1)
        self.assertEqual(ids, [2, 1])
        self.assertLess(text.index("甲"), text.index("乙"))
        self.assertEqual(text.count("甲"), 3000)
        self.assertEqual(text.count("乙"), 9000)
        for percent in ("5.0%", "20.0%", "40.0%", "60.0%", "80.0%"):
            self.assertIn(f"正文约 {percent}", text)
        self.assertEqual(summaries.sample(self.db, 2)[0].count("戊"), 8000)
        for total in (1000, 12000, 45000, 5000000):
            windows = list(summaries.windows(total))
            self.assertEqual(sum(end - start for start, end in windows), min(total, 12000))
            self.assertTrue(all(a[1] <= b[0] for a, b in zip(windows, windows[1:])))

    @patch("book_summaries.chat")
    def test_sample_only_and_repeated_sentences(self, chat):
        self.assertEqual(self.cli("--sample", "1"), 0)
        chat.assert_not_called()
        self.assertFalse(self.folder.exists())
        repeat = "主人公再一次选择了同样的道路并继续前行。" * 6
        self.assertTrue(80 <= summaries.count(repeat) <= 250)
        chat.side_effect = [repeat, repeat, repeat, self.summary]
        self.assertEqual(self.cli("--all"), 1)
        self.assertFalse((self.folder / "1.txt").exists())
        self.assertIn(self.summary, (self.folder / "2.txt").read_text())

    @patch("book_summaries.http.client.HTTPConnection")
    def test_local_chat_rejects_interrupted_response(self, connection):
        client = connection.return_value
        response = client.getresponse.return_value
        response.status = 200
        response.read.return_value = b'{"done":true,"done_reason":"length","message":{"content":"cut"}}'
        with self.assertRaisesRegex(ValueError, "不完整"):
            summaries.chat("local", [])
        connection.assert_called_once_with("127.0.0.1", 11434, timeout=600)
        client.close.assert_called_once()

    @patch("book_summaries.chat")
    def test_read_only_resume_review_and_apply(self, chat):
        chat.return_value = self.summary
        with summaries.connect(self.database) as db:
            self.addCleanup(db.close)
            with self.assertRaises(sqlite3.OperationalError):
                db.execute("UPDATE book SET summary='覆盖'")
        self.assertEqual(self.cli(), 0)
        self.assertEqual(chat.call_count, 1)
        path = self.folder / "1.txt"
        revised = self.summary.replace("简介", "修改")
        path.write_text(path.read_text().replace(self.summary, revised))
        self.assertEqual(self.cli("--all"), 0)
        self.assertEqual(chat.call_count, 2)
        self.assertEqual(self.row(), (None, "markdown"))
        self.assertEqual(self.cli("--apply", "1"), 0)
        self.assertEqual(self.row(), (None, "markdown"))
        self.assertEqual(self.cli("--apply", "1", "2", confirm="yes"), 0)
        self.assertEqual(self.row(), (revised, "text"))
        self.assertEqual(self.row(2), (self.summary, "text"))
        self.assertEqual(self.row(3), ("原简介", "text"))
        self.assertEqual(self.cli("--apply", "1", confirm="yes"), 1)
        self.assertEqual(chat.call_count, 2)

    @patch("book_summaries.chat")
    def test_recheck_and_rollback(self, chat):
        chat.return_value = self.summary
        self.assertEqual(self.cli("--all"), 0)
        self.db.execute("UPDATE book SET summary='用户填写' WHERE id=2")
        self.db.commit()
        self.assertEqual(self.cli("--apply", "1", "2", confirm="yes"), 1)
        self.assertEqual(self.row(), (None, "markdown"))
        self.assertEqual(self.row(2), ("用户填写", "text"))
        self.db.execute("UPDATE content SET txt=replace(txt,'甲','新') WHERE chapter_id=2")
        self.db.commit()
        self.assertEqual(self.cli("--apply", "1", confirm="yes"), 1)
        self.assertEqual(self.row(), (None, "markdown"))

    @patch("book_summaries.chat")
    def test_length_and_invalid_drafts(self, chat):
        chat.side_effect = ["短", "长" * 251, "短", self.summary]
        self.assertEqual(self.cli("--all"), 1)
        self.assertFalse((self.folder / "1.txt").exists())
        path = self.folder / "2.txt"
        (self.folder / "1.txt").write_bytes(path.read_bytes())
        self.assertEqual(self.cli("--apply", "1", confirm="yes"), 1)
        path.write_text(path.read_text().replace(self.summary, "太短"))
        self.assertEqual(self.cli("--apply", "2", confirm="yes"), 1)
        self.assertEqual(self.row(), (None, "markdown"))
        self.assertEqual(self.row(2), ("　 ", "text"))

    def test_catalog_length_boundaries(self):
        for size in (80, 250):
            self.assertEqual(summaries.problem("书" * size + "　\n"), "")
        for size in (79, 251, 345):
            self.assertIn("80 至 250", summaries.problem("书" * size + "　\n"))

    def test_narrator_ignores_dialogue_and_mixed_voices(self):
        for left, right in ("「」", "『』", "“”", '""'):
            dialogue = left + "我" * 50 + right
            self.assertEqual(summaries.narrator_hint("他看见她。" * 6 + dialogue), summaries.THIRD)
        self.assertEqual(summaries.narrator_hint("我说。“他来了。”" * 12), summaries.FIRST)
        self.assertEqual(summaries.narrator_hint("我看她。" * 20), "")
        self.assertEqual(summaries.narrator_hint("我说。"), "")

    @patch("book_summaries.chat")
    def test_both_models_preserve_narrator_on_rewrite(self, chat):
        for model in ("qwen3.5-huihui:4b", "qwen3.5-huihui:9b"):
            chat.side_effect = ["长" * 301, self.summary]
            material = "正文约 0.0% 处：\n【楔子】\n开头\n\n正文约 60.0% 处：\n【远行】\n后文"
            self.assertEqual(summaries.generate(model, "书名", material), self.summary)
            _, messages = chat.call_args.args
            self.assertIn("叙述者的口吻", messages[0]["content"])
            self.assertIn("开头", messages[1]["content"])
            self.assertIn("后文", messages[1]["content"])
            self.assertNotIn("远行", messages[1]["content"])
            self.assertIn("80至250字", messages[1]["content"])
            self.assertIn("沿用原文的人称和语气", messages[-1]["content"])

    @patch("book_summaries.chat")
    def test_commentary_is_rewritten_only_during_generation(self, chat):
        old = "故事以京城为背景，围绕两家人的争端展开。" + self.summary
        self.assertFalse(summaries.problem(old))
        chat.side_effect = [old, "我叫陈三。" + self.summary]
        result = summaries.generate("local", "书名", "原文")
        self.assertTrue(result.startswith("我叫陈三。"))
        chat.side_effect = ["小说描写了" + self.summary, self.summary + "其间穿插了几件趣事。"]
        with self.assertRaisesRegex(ValueError, "书评套话"):
            summaries.generate("local", "书名", "原文")


if __name__ == "__main__":
    unittest.main()
