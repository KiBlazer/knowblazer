# 召回门控泛化实验

**结论为暂不启用。** 新增的 `eval --support-gate` 只用于离线评估。CLI recall、MCP、原有试用配置和默认策略均保持不变。

## 方法

固定 M2M3M4、原有来源优先级、过期处理与显式更正。三组分别关闭门控、使用原始候选最高分阈值 28（B28）、在 B28 上增加正文支持检查（support-v3）。

- 保持空候选拒绝。低分时只用原始查询和单个入选段落正文计算支持度。移除显式项目标签、停用词及低信息词，保留未命中词作为分母。英文按词和标识符，中文按双字组合。常规要求覆盖四分之三，长问句、多段标识符与混合语言有额外匹配规则。
- 同一段还要满足数值、版本、链接及明确缺失信息等启发式检查。高分组只有明确数量问题会因首段不支持而被否决。规则无法验证事实真伪，也可能误读单位、近义表达及无关数字。
- 只整组放行或拒绝，保持原有排序、过滤与裁剪。放行可同时恢复错误来源。实验不读答案标注或禁用列表做决策。

## 结果

各格为前五命中数与无答案正确拒绝数。分母为有答案题数和无答案题数。三个独立合成集依次用于不同轮次，只有最后的 GateAudit 在 v3 冻结时仍是全新测试。现在均为已知回归集。

| 题集 | 分母 | 无门控 | B28 | support-v3 |
|---|---|---|---|---|
| P1 | 30 / 6 | 30 / 0 | 6 / 6 | 30 / 6 |
| [GateBlind](gateblind.md) | 16 / 8 | 15 / 0 | 4 / 4 | 11 / 5 |
| [GateConfirm](gateconfirm.md) | 16 / 8 | 15 / 0 | 6 / 4 | 14 / 7 |
| [GateAudit](gateaudit.md) | 16 / 8 | 16 / 0 | 4 / 6 | 7 / 5 |

独立套件分别要求保留无门控命中的至少 80%，正确拒绝至少 6/8，且不丢失 B28 命中。仅 GateConfirm 通过。GateAudit 漏掉 9 个有答案命中，其中项目题 4 道、标识符 3 道、中文任务 2 道。与 B28 相比，该套件新增 3 次无答案误放行，同时纠正 2 次误放行。GateAudit 没有禁用来源标注。P1、GateBlind、GateConfirm 分别新增 23、6、8 道禁用来源曝光。

下一轮应分开评估候选段落的事实支持和整组交付风险。继续在已知题上调整词表或阈值无法证明泛化。

## 复跑

需要本机已授权的冻结匹配配置，PROFILE 指向该文件。以下在源码根目录使用 Bash。输出目录仅供本机使用。

```bash
set -eu
umask 077
d=$(mktemp -d)
go build -o "$d/kb" ./cmd/knowblazer
for suite in gateblind gateconfirm gateaudit; do
  f=internal/eval/testdata/$suite
  args=(eval --repo "$f/snapshot" --cases "$f/cases.jsonl"
    --as-of 2026-12-27T12:00:00+08:00 --split all --redaction synthetic
    --format json --match-config "${PROFILE:?}" --suppress-superseded --explicit-corrections)
  gate=(--experiment B --exp-max-score 28 --baseline-gate)
  "$d/kb" "${args[@]}" > "$d/$suite-off.json"
  "$d/kb" "${args[@]}" "${gate[@]}" > "$d/$suite-b28.json"
  "$d/kb" "${args[@]}" "${gate[@]}" --support-gate > "$d/$suite-support.json"
  python3 scripts/check-gate.py "$d/$suite-"{off,b28,support}.json || test "$?" = 1
done
```

检查脚本接受评估器生成的可信报告。返回 0 表示通过，1 表示候选未达标，参数或报告条件不匹配返回 2。每套单独判断，不用总体均值掩盖单套失败。
