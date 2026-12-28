# 逐段可回答性实验

**仅供离线评估。** 四套独立合成回归均未达到拒绝率要求。默认召回、MCP 和原有进程试用均未接入此策略。

## 决策顺序

使用固定匹配配置。在原前五候选中先执行启用的历史替代和显式更正，再按原顺序检查剩余各段的正文。删除后不补位，展示顺序由剩余排名重新生成。空结果计为拒绝。项目标签或时效线索不明确时保持谨慎。显式范围冲突、针对当前任务的失效标记、明确事实问题的缺失证据可否决单段。这些检查依赖正文表述，不能证明陈述为真，也没有读取评测禁用列表。

`--section-gate` 需要 `--match-config`，不能与 B28 或 support-v3 整组实验叠加。未指定时关闭。私有匹配诊断中的 SectionRemoved 表示此步骤删除的段数，SectionVetoed 为其中明确否决的段数。零值省略。

| 模式 | 保留条件，明确否决优先 | 真实 dev 前五 | 无答案拒绝 | P1 dev 前三 |
|---|---|---:|---:|---:|
| strict | 单段正文支持 | 17/28 | 7/7 | 15/15 |
| hybrid | 正文支持或该段原始分 ≥28 | 23/28 | 6/7 | 15/15 |
| guarded | 正文支持或原始前五最高分 ≥28 | 28/28 | 6/7 | 15/15 |

只有 guarded 满足真实开发集命中保护条件。该模式保留了原分数兜底的局限。冻结后才在新测试集上验收，未按结果改选策略。

## 验收

表中每格依次列出前五命中、无答案正确拒绝、禁用来源曝光的题数。关闭门控仍启用 M2M3M4 和既有更正策略。GateAudit 没有禁用标注。

| 题集 | 分母 | 关闭门控 | B28 | support-v3 | guarded |
|---|---|---|---|---|---|
| 真实冻结集 | 40 / 10 / 10 | 38 / 0 / 3 | 38 / 9 / 3 | 38 / 9 / 3 | 38 / 9 / 3 |
| P1 | 30 / 6 / 30 | 30 / 0 / 29 | 6 / 6 / 6 | 30 / 6 / 29 | 30 / 6 / 23 |
| GateBlind | 16 / 8 / 16 | 15 / 0 / 11 | 4 / 4 / 3 | 11 / 5 / 9 | 12 / 4 / 4 |
| GateConfirm | 16 / 8 / 16 | 15 / 0 / 15 | 6 / 4 / 6 | 14 / 7 / 14 | 14 / 3 / 13 |
| GateAudit | 16 / 8 / — | 16 / 0 / — | 4 / 6 / — | 7 / 5 / — | 8 / 3 / — |
| SectionHoldout | 16 / 8 / 16 | 16 / 0 / 16 | 8 / 4 / 8 | 15 / 1 / 15 | 14 / 0 / 15 |

本轮只有 SectionHoldout 是新增盲测。四套 24 题分别要求保留无门控命中的至少 80%、正确拒绝至少 6/8、保留 B28 命中及交付证据。四套均未达标。真实集 guarded 与 B28 逐题 Rows 一致。P1 曝光较 support-v3 减少 6 题，较 B28 增加 17 题。

新盲测失败后使用冻结二进制做归因。Q17–Q20 原本被 B28 拒绝，strict 也会放行这四题。Q21 只在整组分数兜底下放行。Q22–Q24 在 strict 仍被放行。这意味着 8 道误召回中，仅取消兜底能修复 1 道。后续需要验证段落是否把请求的属性和值关联到了正确对象，例如密钥轮换周期与密钥本身。当前题集今后只作已知回归使用。

## 复跑

使用受控本机冻结配置。以下命令在源码根目录用 Bash 执行。检查程序返回 1 表示指标不通过，2 表示输入条件不匹配。

```bash
set -eu
umask 077
d=$(mktemp -d)
go build -o "$d/kb" ./cmd/knowblazer
for suite in sectionholdout gateblind gateconfirm gateaudit; do
  f=internal/eval/testdata/$suite
  args=(eval --repo "$f/snapshot" --cases "$f/cases.jsonl"
    --as-of 2026-12-27T12:00:00+08:00 --split all --redaction synthetic
    --format json --match-config "${PROFILE:?}" --suppress-superseded --explicit-corrections)
  "$d/kb" "${args[@]}" > "$d/$suite-off.json"
  "$d/kb" "${args[@]}" --experiment B --exp-max-score 28 --baseline-gate > "$d/$suite-b28.json"
  "$d/kb" "${args[@]}" --section-gate guarded > "$d/$suite-guarded.json"
  python3 scripts/check-gate.py "$d/$suite-"{off,b28,guarded}.json || test "$?" = 1
done
```
