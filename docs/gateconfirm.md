# P1 确认门控盲测合成夹具

`internal/eval/testdata/gateconfirm/` 是一份独立、盲写的公开合成确认语料，只包含 `holdout` 主题，用于后续人工确认门控行为；构建本语料时未查看算法实现、未运行评估、未调参，也未读取私有、家目录或隔离区数据。

## 内容

- `cases.jsonl`：24 个互不重复的主题，每题一个 `holdout` 用例。16 道有答案题中英文各 8 道，8 道 `no_answer` 题中英文各 4 道。
- 有答案题混合口语化与短查询，覆盖技术标识符、复合路径、项目限定以及 `identifier`、`technical_identifier`、`chinese_task`、`project`、`cross_project`、`conflict` 场景。
- 每个主题有 1 至 2 篇合成笔记。`no_answer` 题的笔记与查询有较强词面重叠，但确实缺少被问事实；无答案题不设 `accept`，也不设 `forbid`。
- `snapshot/projects/` 仅包含 `atlas`、`kestrel`、`yunque` 三个项目档案。
- `provenance.json`：声明全部来源为合成数据、`contains_private_data` 为 `false`、固定参考时间为 `2026-12-27T12:00:00+08:00`，并记录配额、隔离策略、分类和盲写约束。每条用例理由均含 `gateconfirm synthetic`。

## 结构校验

`internal/eval/gateconfirm_test.go` 只校验结构：provenance、固定 as-of、字段合法性、24 个 holdout 主题、16/8 配额与中英平衡、每主题 1 至 2 篇笔记、来源目录隔离、证据原文精确存在以及项目档案存在。不调用召回或评估计分。

```bash
go test ./internal/eval -run TestGateConfirmCorpusStructure -count=1
```

如需人工单独查看，可使用现有 CLI 显式指定该夹具和固定时间；这不属于本语料的构建或结构测试，也未在本次工作中执行。

```bash
out=$(mktemp -d)
f=internal/eval/testdata/gateconfirm
go run ./cmd/knowblazer eval --repo "$f/snapshot" --cases "$f/cases.jsonl" \
  --as-of 2026-12-27T12:00:00+08:00 --split holdout --redaction synthetic --format json > "$out/gateconfirm.json"
```
