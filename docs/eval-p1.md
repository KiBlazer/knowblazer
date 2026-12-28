# P1-06 独立公开合成评估夹具

`internal/eval/testdata/p1/` 提供独立于旧 5 题夹具的公开合成召回评估语料，可直接由现有 `eval` CLI 读取，不修改评估器、召回算法或评分规则。该语料未用于调参，结构测试不运行召回。

## 内容

- `cases.jsonl`：36 题，覆盖 `identifier`、`chinese_task`、`project`、`cross_project`、`conflict`、`no_answer` 六类；每类在 dev 与 holdout 各 3 题，两侧各 18 题。
- `snapshot/`：全部为合成来源。来源按 `experience/<split>/<topic>/` 隔离，项目档案在 `projects/`。dev 与 holdout 的主题、来源互不共享；每题 accept/forbid 只引用本题主题目录内的来源。
- `provenance.json`：记录来源声明、固定时间、脱敏类型、分类、隔离策略和 12 组长短查询对。`contains_private_data` 为 `false`，所有题目理由含 `P1 synthetic`。
- 长短查询对覆盖全部六类、dev/holdout 各 6 对：同一对共享主题、来源、场景、项目和标准证据，仅短查询与长查询长度不同。
- 对抗陷阱：标识符前缀/近似名、中英文矛盾干扰、项目内误导说法、跨项目同词干扰、旧结论与更正冲突，以及有词面重叠但实际无答案的查询。

固定参考时间：`2026-04-18T10:30:00+08:00`。

## 结构校验

`internal/eval/p1_test.go` 只做结构检查：校验 provenance、固定 as-of、题目字段与六类配额、分割与主题/来源隔离、来源和证据存在且匹配、长短查询对标签一致，以及对抗性 forbid 覆盖。不调用召回或评估计分。

```bash
go test ./internal/eval -run TestP1CorpusStructure -count=1
```

后续如需人工查看，可使用现有 CLI 显式指定公开夹具和固定时间；这属于单独运行评估，不属于本语料的构建或结构测试。

```bash
out=$(mktemp -d)
f=internal/eval/testdata/p1
go run ./cmd/knowblazer eval --repo "$f/snapshot" --cases "$f/cases.jsonl" \
  --as-of 2026-04-18T10:30:00+08:00 --split dev --redaction synthetic --format json > "$out/p1-dev.json"
```

## P1 首轮对照结果

按上面的固定时间使用 `--split all`。数据集摘要前缀为 `45043c7ddf`，快照摘要前缀为 `993078af7b`。合成题不计入 P0 真实基线。

| 策略 | Hit@1 | Hit@3 | 无答案拒绝 | 禁用来源曝光 |
|---|---:|---:|---:|---:|
| 默认 | 19/30 | 30/30 | 0/6 | 30/30 |
| 冻结试用 | 4/30 | 6/30 | 6/6 | 6/30 |
| 去门控对照 | 20/30 | 30/30 | 0/6 | 29/30 |

去门控对照使用 `--match-config "$PROFILE" --suppress-superseded --explicit-corrections`。冻结试用额外传入 `--experiment B --exp-max-score 28 --baseline-gate`。两者使用同一份 P0-05/06 冻结配置，配置不随仓库分发。

完整试用误拒 24 道有答案题，其中 dev 13 道、holdout 11 道。曝光下降同时伴随大量正确来源丢失。关闭门控恢复全部前三命中，也放行了所有无答案题。保留默认行为，未根据这些结果修改阈值。后续复跑应视为已知回归测试。
