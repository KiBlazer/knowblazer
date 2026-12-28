# Agent 事实级可回答性验证

核验提示在两轮自然问法测试中均正确引用全部 16 个来源，并拒绝全部 8 道无答案题。精确值匹配分别为 13/16、12/16，未达预设的 90%。目前仅供实验使用。

## 设计

用固定 M2M3M4 匹配、原始排序、历史替代和显式更正，关闭分数门控。三套公开合成题均保留了全部 16 个目标证据。检索端三套均拒绝 0/8，分别有 16、15、16 道有答案题暴露禁用来源。下表衡量 Agent 最终引用和作答，不能据此声称检索曝光下降。

同一个 MiniMax-CN DeepSeek-Flash 模型使用 high 推理，比较[普通问答](control.txt)与[事实核验](verify.txt)。每题每条件启动全新 Pi 进程，禁用工具、MCP、扩展、技能、项目上下文和会话保存。模型只接收问题、项目名和展示顺序下的可见段落，段落使用匿名来源 ID。它没有接收标准答案、场景、标注理由、禁用列表、文件路径元数据或排名分数。正文中原有的路径仍可见。

| 题集和轮次 | 普通精确值 | 核验精确值 | 普通拒绝 | 核验拒绝 |
|---|---:|---:|---:|---:|
| SectionHoldout 已知回归 | 15/16 | 16/16 | 7/8 | 8/8 |
| FactHoldout 自然问法 1 | 9/16 | 13/16 | 6/8 | 8/8 |
| FactHoldout 自然问法 2 | 10/16 | 12/16 | 5/8 | 8/8 |
| FactConfirm 明确值格式 1 | 16/16 | 16/16 | 8/8 | 8/8 |
| FactConfirm 明确值格式 2 | 16/16 | 16/16 | 8/8 | 8/8 |

- 正确答案要求引用可见且被认可的来源，值是该段原文子串，并与冻结字面值一致。拒绝要求两个字段都是空字符串。评分器把非空回复计为作答。例如已知集普通提示 Q17 引用“没有记录固定周期”，语义上已经表达不确定，按协议仍未拒绝。
- 自然问法中核验提示未引用禁用来源。逐题核对发现，精确值失分来自范围差异，例如返回“Quorin 项目”而标注为“Quorin”，以及回答“7”而标注为“revision 7”。保留原计分。核验提示两轮 22/24 条输出一致。普通提示第一轮有一次错引其他项目。
- 明确值格式的确认集是新增的不同题目，两种提示均满分且两轮输出一致。这个结果无法单独证明格式提示带来的因果改善。三套共 72 个独立题目、240 份回复。复跑不增加独立题目数量。
- 两个新集由隔离 Pi 会话编写，与答题端使用同一模型。题量有限，均为单段可回答或缺失事实的合成题。未覆盖真实私人任务、多个段落联合推理或真实用户误用率。干扰指令仅作有限测试，不能证明对任意注入安全。

## 复跑

从源码根目录使用 Bash。PROFILE 指向已授权的冻结 M2M3M4 JSON。导出只在本机执行。`--redaction synthetic` 是数据声明，不会自动脱敏。禁止将私人数据当作合成数据传给模型。使用独立输出目录，每次复跑需重新创建。

```bash
set -eu
umask 077
d=$(mktemp -d)
go build -o "$d/kb" ./cmd/knowblazer
suite=factholdout
f=internal/eval/testdata/$suite
args=(eval --repo "$f/snapshot" --cases "$f/cases.jsonl"
  --as-of 2026-12-27T12:00:00+08:00 --split all --redaction synthetic
  --match-config "${PROFILE:?}" --suppress-superseded --explicit-corrections)
"$d/kb" "${args[@]}" --format packets > "$d/$suite.packets"
"$d/kb" "${args[@]}" --manifest > "$d/$suite.manifest"
python3 scripts/replay-facts.py "$d" "$suite"
```

默认只验证公开输入包的 SHA-256。可选题集为 sectionholdout、factholdout、factconfirm。仅当明确允许把该公开合成包交给已配置的 Pi 模型时运行下一段。每套生成 48 次模型请求，可能产生费用。运行器拒绝未知摘要和已有回复的目录。离线评分只需最后一行。

```bash
python3 scripts/replay-facts.py "$d" "$suite" --send-to-pi
python3 scripts/score-facts.py "$d" "$suite"
```

评分输出的 passed 针对核验条件。要求无答案 8/8 正确拒绝、可见答案精确值至少 90%、无格式错误、无不可溯源或禁用引用、普通提示正确的题目不得退化。另看 visible 与 retrieval_miss，避免召回遗漏缩小分母。原始试验在传输失败时允许重试一次，复跑脚本遇到传输失败会停止。

## 使用边界

这是使用现有 Agent 的验证流程。Knowblazer 生产召回没有新增模型调用，没有改动默认策略或全局 Agent 指令。下一轮适合在同一批任务上对照明确值类型前后的表现，区分事实引用、输出格式和多来源冲突。
