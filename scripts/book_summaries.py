"""Generate local Ollama drafts for missing SQLite book summaries, then review and apply."""
import argparse
import hashlib
import http.client
import json
import re
import sqlite3
import sys
import time
from contextlib import closing
from pathlib import Path

DEFAULT_MODEL = "qwen3.5-huihui:9b"
MIN_LENGTH, MAX_LENGTH = 80, 250
# 与网站共用提示词。Go 编译时会把这些文件嵌入可执行文件。
PROMPTS = Path(__file__).resolve().parents[1] / "internal" / "models"
FIRST = (PROMPTS / "summary_first.txt").read_text(encoding="utf-8").strip()
THIRD = (PROMPTS / "summary_third.txt").read_text(encoding="utf-8").strip()
SYSTEM = (PROMPTS / "summary_system.txt").read_text(encoding="utf-8").strip()
REWRITE = (PROMPTS / "summary_rewrite.txt").read_text(encoding="utf-8").strip()
TASK = (PROMPTS / "summary_task.txt").read_text(encoding="utf-8").strip()


def windows(total):
    # 用实际字数定位，避免短章、单章长文以及各卷大小差异造成偏移。
    end = 0
    # 开篇 3000 字，其余分布在千分之二及 5%、20%、40%、60%、80% 附近。
    for permille in (0, 2, 50, 200, 400, 600, 800):
        size = 3000 if permille == 0 else 1500
        start = max(end, total * permille // 1000)
        if start >= total:
            break
        end = min(total, start + size)
        yield start, end


def sample(db, book_id):
    chapters = db.execute("""
        SELECT c.id, c.title, length(t.txt)
        FROM chapter c JOIN content t ON t.chapter_id=c.id
        LEFT JOIN volume v ON v.id=c.volume_id AND v.book_id=c.book_id
        WHERE c.book_id=? AND c.deleted_at IS NULL AND length(t.txt)>0
          AND (c.volume_id=0 OR (v.id IS NOT NULL AND v.deleted_at IS NULL))
        ORDER BY v.sort_order=0, v.sort_order, v.id, c.id
    """, (book_id,)).fetchall()
    total = sum(n for _, _, n in chapters)
    if total < 1000:
        raise ValueError("有效正文不足 1000 字，跳过")
    excerpts, ids = [], []
    for start, end in windows(total):
        offset = 0
        parts = []
        for cid, title, size in chapters:
            if offset >= end:
                break
            left = max(start, offset)
            right = min(end, offset + size)
            if left < right:
                body, = db.execute("SELECT substr(txt,?,?) FROM content WHERE chapter_id=?",
                                   (left - offset + 1, right - left, cid)).fetchone()
                if len(parts) < 16:
                    parts.append(f"【{title[:40]}】\n{body.strip()}")
                else:
                    parts.append(body.strip())
                if not ids or ids[-1] != cid:
                    ids.append(cid)
            offset += size
        excerpts.append(f"正文约 {start / total:.1%} 处：\n" + "\n".join(parts))
    return "\n\n".join(excerpts), ids


def chat(model, messages):
    request = {
        "model": model, "messages": messages, "stream": False, "think": False,
        "options": {"temperature": 0.25, "num_ctx": 16384, "num_predict": 1024},
    }
    with closing(http.client.HTTPConnection("127.0.0.1", 11434, timeout=600)) as client:
        client.request("POST", "/api/chat", json.dumps(request, ensure_ascii=False).encode(),
                       {"Content-Type": "application/json"})
        response = client.getresponse()
        if response.status != 200:
            raise RuntimeError(f"Ollama HTTP {response.status}: {response.read(300).decode(errors='replace')}")
        result = json.load(response)
    if not result.get("done") or result.get("done_reason") != "stop" or result.get("error"):
        raise ValueError("Ollama 返回不完整")
    answer = result.get("message", {}).get("content", "").strip()
    if not answer or "材料不足" in answer or "<think>" in answer:
        raise ValueError("材料不足或模型未返回有效简介")
    return answer


def count(text):
    return len("".join(text.split()))


def problem(text):
    sentences = [s for s in re.split(r"[。！？!?]", "".join(text.split())) if len(s) >= 16]
    if len(set(sentences)) < len(sentences):
        return "有重复长句"
    if not MIN_LENGTH <= count(text) <= MAX_LENGTH:
        return f"共 {count(text)} 字，不在 {MIN_LENGTH} 至 {MAX_LENGTH} 字范围内"
    return ""


def narrator_hint(body):
    # 只在叙述文字里有明显倾向时给出单一示例，避免对白中的“我”误导模型。
    narration = re.sub(r'[「『“"].*?[」』”"\n]', '', body)
    first = narration.count("我")
    third = narration.count("他") + narration.count("她")
    if first >= 10 and first >= 2 * third:
        return FIRST
    if third >= 10 and third >= 2 * first:
        return THIRD
    return ""


def generation_problem(text):
    # 保留旧稿和人工编辑内容原有的审核规则。
    if re.search(r"(小说|故事|本书|本文|作品)(主要)?(以|围绕|描写了?|讲述了?|讲的是|聚焦于|通过|展现了)|围绕[^。！？]{1,60}展开|穿插了",
                 "".join(text.split())):
        return "使用了书评套话"
    return problem(text)


def generate(model, title, material):
    # 章名常是诗句或双关语，供人工核对即可，避免模型将其误作人物或情节。
    body = re.sub(r"^【[^\n]*】\n", "", material, flags=re.MULTILINE)
    hint = narrator_hint(body)
    messages = [{"role": "system", "content": SYSTEM},
                {"role": "user", "content": f"书名：{title}\n\n{body}\n\n{hint}\n\n{TASK}"}]
    answer = chat(model, messages)
    error = generation_problem(answer)
    if error:
        messages.extend([
            {"role": "assistant", "content": answer},
            {"role": "user", "content": REWRITE},
        ])
        answer = chat(model, messages)
        error = generation_problem(answer)
        if error:
            raise ValueError(f"重写后{error}，未保存")
    return answer


def connect(path, write=False):
    uri = path.resolve().as_uri() + ("?mode=rw" if write else "?mode=ro")
    return sqlite3.connect(uri, uri=True, timeout=5)


def source(db, book_id):
    row = db.execute("SELECT title, author_id, summary FROM book WHERE id=? AND deleted_at IS NULL",
                     (book_id,)).fetchone()
    if not row or (row[2] or "").strip():
        raise ValueError(f"#{book_id} 图书不存在、已删除或已有简介")
    title, author, previous = row
    material, ids = sample(db, book_id)
    fingerprint = hashlib.sha256(material.encode()).hexdigest()
    return {"id": book_id, "title": title, "author_id": author,
            "chapters": ids, "sha256": fingerprint}, material, previous


def draft(db, book_id, model, path):
    # 只在取样时持有读事务。推理可能耗时数分钟。
    with db:
        db.execute("BEGIN")
        info, material, _ = source(db, book_id)
    print(f"#{book_id} 《{info['title']}》 {model}，取样 {len(info['chapters'])} 章", flush=True)
    start = time.monotonic()
    summary = generate(model, info["title"], material)
    header = json.dumps({"source": info, "model": model}, ensure_ascii=False)
    with path.open("x", encoding="utf-8") as out:
        out.write(f"{header}\n\n{summary}\n")
    print(f"{count(summary)} 字，耗时 {time.monotonic() - start:.1f} 秒，待审稿 {path}", flush=True)


def review(folder, book_ids):
    approved = []
    for book_id in book_ids:
        path = folder / f"{book_id}.txt"
        header, _, body = path.read_text(encoding="utf-8").partition("\n")
        data = json.loads(header)
        info = data.get("source") if isinstance(data, dict) else None
        summary = body.strip()
        if not isinstance(info, dict) or info.get("id") != book_id or not info.get("title"):
            raise ValueError(f"{path} 待审稿信息不匹配")
        error = problem(summary)
        if error:
            raise ValueError(f"{path} 正文{error}")
        print(f"\n#{book_id} 《{info['title']}》 {count(summary)} 字\n\n{summary}\n")
        approved.append((info, summary))
    if input(f"将以上 {len(approved)} 份简介写入书库？输入 yes 确认：").strip() != "yes":
        return []
    return approved


def apply(db, approved):
    with db:
        db.execute("BEGIN IMMEDIATE")
        for info, summary in approved:
            book_id = info["id"]
            current, _, previous = source(db, book_id)
            if current != info:
                raise ValueError(f"#{book_id} 图书信息或抽样正文有变化，请重新生成")
            updated = db.execute("""
                UPDATE book SET summary=?, summary_format='text'
                WHERE id=? AND deleted_at IS NULL AND summary IS ?
            """, (summary, book_id, previous))
            if updated.rowcount != 1:
                raise ValueError(f"#{book_id} 写入失败")


def run(args):
    folder = args.drafts or args.database.parent / "summary-drafts"
    if args.apply:
        print(f"目标书库 {args.database.resolve()}")
        approved = review(folder, list(dict.fromkeys(args.apply)))
        if approved:
            with closing(connect(args.database, write=True)) as db:
                apply(db, approved)
        print(f"已写入 {len(approved)} 本")
        return 0

    with closing(connect(args.database)) as db:
        if args.sample is not None:
            db.execute("BEGIN")
            info, material, _ = source(db, args.sample)
            print(f"《{info['title']}》\n\n{material}")
            return 0
        if args.book_id:
            ids = list(dict.fromkeys(args.book_id))
        else:
            rows = db.execute("SELECT id, summary FROM book WHERE deleted_at IS NULL ORDER BY id")
            ids = [key for key, summary in rows if not (summary or "").strip()]
        folder.mkdir(mode=0o700, parents=True, exist_ok=True)
        pending = [key for key in ids if not (folder / f"{key}.txt").exists()]
        skipped = len(ids) - len(pending)
        if not (args.book_id or args.all):
            pending = pending[:args.limit]
        print(f"准备生成 {len(pending)} 本，跳过已有待审稿 {skipped} 本")
        failed = 0
        for key in pending:
            try:
                draft(db, key, args.model, folder / f"{key}.txt")
            except ValueError as err:
                failed += 1
                print(f"#{key} 失败：{err}", file=sys.stderr)
        print(f"生成 {len(pending)-failed} 本，失败 {failed} 本，未修改书库")
        return int(failed > 0)


def main():
    parser = argparse.ArgumentParser(description="用本机 Ollama 生成缺失简介的待审稿，默认只读并处理一本")
    parser.add_argument("database", type=Path, help="book.sqlite 路径")
    parser.add_argument("--drafts", type=Path, help="待审目录，默认在数据库同级的 summary-drafts 下")
    parser.add_argument("--model", default=DEFAULT_MODEL, help=f"默认 {DEFAULT_MODEL}")
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--book-id", type=int, nargs="+", help="仅生成指定图书")
    group.add_argument("--limit", type=int, default=1, help="本次最多生成几本，默认 1")
    group.add_argument("--all", action="store_true", help="生成全部缺失的简介")
    group.add_argument("--sample", type=int, help="查看指定图书的抽样原文，不调用模型")
    group.add_argument("--apply", type=int, nargs="+", help="预览并确认写入指定图书的待审稿")
    args = parser.parse_args()
    if args.limit <= 0:
        parser.error("--limit 必须大于零")
    try:
        return run(args)
    except (EOFError, OSError, sqlite3.Error, ValueError, RuntimeError, http.client.HTTPException) as err:
        print(f"操作中止：{err}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
