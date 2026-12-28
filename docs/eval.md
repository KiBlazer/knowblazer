# 离线召回评估

## 公开合成夹具

在仓库根目录使用 Bash 和 Go 1.22 或更新版本。以下命令把报告放在独立临时目录。

```bash
out=$(mktemp -d)
f=internal/eval/testdata
args=(eval --repo "$f/snapshot" --cases "$f/cases.jsonl" --as-of 2026-12-26T12:00:00+08:00 --split all --redaction synthetic)
go run ./cmd/knowblazer "${args[@]}" --format json > "$out/base.json"
go run ./cmd/knowblazer "${args[@]}" --baseline "$out/base.json"
go run ./cmd/knowblazer "${args[@]}" --manifest > "$out/manifest.json"
```

[首份合成报告](../internal/eval/testdata/report.json) 使用算法基线 9024662、未提交评估器 P0-01-v1+uncommitted、计分规则 1。报告中的 synthetic 表示合成数据，全部 5 题均不计入真实 50 题。Q1 命中第 1 名，Q2 命中第 3 名且暴露禁止来源，Q3 的中文版本查询未命中，Q4 正确拒绝，Q5 因 cache 弱相关误召回。预期 Hit@1 为 1/3，Hit@3 为 2/3，MRR@5 为 4/9，拒绝率为 1/2，证据保留率为 2/2。Q2、Q3 的适用性由合成标注指定。额外生产路径用例见 TestDelivery 和 TestConflictAndProject。

原版 golden.txt 在接入观测前用任务 orbit 生成，仅替换生成时间。TestGolden 逐字节比较固定时间的 Pack。用 go test ./internal/eval ./internal/recall 复核，包括人工修改旧排名的对比。

## 读报告

默认 dev，holdout 单独运行，all 同时列出总体、分组、场景和分组内场景。Rank 为重排前第一个正确来源的位置，0 表示未命中或无答案。Ranked、Display、Visible 分别记录检索、展示顺序和实际可见正文。Candidates 记录各匿名段落的得分、优先级及阈值判定。Clipped 包括部分和全部裁剪，PackClipped 表示整包超长。

Rates 中 Sum 为累积贡献，N 为适用题数。Value 为空表示无分母。Hit 和 MRR 只看有答案题，Reject 只看无答案题是否未入选任何段落。ForbiddenRetrieved 和 Exposure 分别统计有禁用标注题中的入选和正文曝光。Retention 只看前五命中的题，以同来源短句统一空白后匹配。经验成本排除生成标题、分隔符、裁剪标记和空结果提示。完整 Pack 按最终字节和 Unicode 码点统计。无本地分词器，Tokens 为 null。LatencyNS 为同进程预热后 3 轮生产观测调用的纳秒耗时，按最近秩统计 P50/P95，计分只取第一轮。耗时不参与对比。

比较要求相同快照、题集、时间、分组、脱敏声明、报告结构、计分规则和检索参数。算法版本允许变化。旧报告按 Schema 完整校验：缺失、null、类型错误、参数不符、字段之间逻辑不一致或指标与排名不一致都会返回 2，且不输出部分结果；合法的 0/false（未命中、未拒绝、证据未保留等）正常接受。Directions 按有答案题的倒数排名或无答案题的拒绝结果判定，交付变化另看 Changes 的新旧指标。更新算法时同步更新报告 Algorithm，修改评分时递增 Scoring。

报告区分四类版本：Algorithm 是召回算法基线提交（当前 9024662+scope-v1，包含项目范围及有效性过滤）；Evaluator 是评估器版本，未提交或无法确认干净构建后缀为 `+uncommitted`，正式冻结后为 `P0-01-v1@<提交>`；Scoring 是计分规则版本；Schema 是报告结构版本。正式冻结后在干净工作树上执行 `go build -o /path/to/knowblazer ./cmd/knowblazer`，Go 构建信息会记录提交；也可显式固定提交号：`go build -ldflags "-X github.com/knowblazer/knowblazer/internal/eval.evaluatorCommit=$(git rev-parse HEAD)" -o /path/to/knowblazer ./cmd/knowblazer`。不得手工填写未经核实的提交号。修改评估器语义时递增 P0-01-vN，修改计分时递增 Scoring。CLI 完成返回 0，输入或可比性错误返回 2，读取或运行失败返回 1。检查退出码时用编译后的程序，go run 会包装非零退出码。

## 真实基线待验证

缺少获授权的只读脱敏快照、冻结题集、人工复核记录和固定参考时间。以下命令仅供获得授权后使用。先设置 SNAPSHOT、PRIVATE、AS_OF，分别指向快照目录、快照外受控目录和带偏移的 RFC3339 时间。只使用可信的冻结挂载，运行期间禁止替换文件或链接。工具拒绝上级路径和符号链接。仅保留生产经验、偏好、决策原则、涉及的项目档案和当地当天及前一天 Daily。不要放入其他私有数据。manual 仅记录人工脱敏声明，工具不会自动脱敏。

```bash
umask 077
go run ./cmd/knowblazer eval --repo "${SNAPSHOT:?}" --as-of "${AS_OF:?}" --manifest > "${PRIVATE:?}/sources.json"
```

清单含相对路径、生产段落序号和正文 SHA-256，仅限标注者。无子标题的文件用 #s1。按 [JSONL 示例](../internal/eval/testdata/cases.jsonl) 每行填写一个 UTF-8 对象。使用匿名 ID 和单一主题，project 为空时不加载项目。accept 可列等价来源，证据从对应正文摘录。forbid 仅列明确错误的来源。跨项目和历史冲突必须有反例。无答案的 accept 为空。先查依据和同义词，人工复核并保存理由、版本和复核记录，再看排名。证据不足的题另行补足。分段变化后重新映射并复核。

正式配额由人工验收。identifier、chinese_task、project 各 10 题，cross_project、conflict 各 5 题，no_answer 10 题。至少 5 个中文长短查询对、5 个含真实技术词的无答案题。按主题隔离，改写和整理版同组。holdout 至少 10 题覆盖六类，含至少 2 个无答案。调参只看 dev。冻结后在正式验收时运行以下命令。

```bash
go run ./cmd/knowblazer eval --repo "${SNAPSHOT:?}" --cases "${PRIVATE:?}/cases.jsonl" --as-of "${AS_OF:?}" --split all --redaction manual --format json > "$PRIVATE/real-v1.json"
```

在受控目录保留报告和清单，单列标识符误匹配、跨项目干扰、无答案误召回及零失败场景。标签修订须换版本并重跑两版。曝光数据无法证明 Agent 采纳或节省工时。

## 隔离实验开关（P0-02）

默认关闭；不传 `--experiment`（或传 `off`）时，`eval`、`recall.Generate` 与 `recall.Observe` 的排名、展示、正文、成本与原有输出逐字节一致，当前报告 `Algorithm` 为 `9024662+scope-v1`。实验只作用于原始前五确定后、展示重排前的整组判断：拒绝时清空本次 `Ranked`/`Display`/`Visible`，经验成本为 0，按原模板重新渲染整包；不补第六名，不改 `Admitted` 与 `MinScore` 语义。

显式开关：`--experiment off|B|C|D|E`。B 比较原始前五最高分与 `--exp-max-score`；C 用 `--exp-anchor-min`（默认 2）和 `--exp-anchor-coverage`（默认 0.5）判断技术锚点覆盖，锚点按正文完整命中、拆分命中和路径命中分别统计，锚点不足或仅缺一个词时保护保留；D 用 `--exp-common-df`（默认 0.2）、`--exp-effective-min`（默认 2）和 `--exp-effective-coverage`（默认 0.6）判断文档频率加权的有效词覆盖，同样保护仅缺一个有效词；E 以 `--exp-combine or|and` 组合 C 与 D。无技术词或有效词不足时对应特征记为不可用，不据此拒绝。

每套实验报告使用独立的 `Algorithm` 配置标识（如 `P0-02-C-min2-cov0.333333-v1`），不标为 `9024662`；Schema 与 Scoring 版本、报告参数与兼容性校验不变。需要逐题诊断时传 `--diagnostics <受控目录>/diagnostics.json`，只写原始入选数、决策、原因、分数与锚点/有效词统计；诊断不进入报告、不占 Pack 预算。`--diagnostics` 需要同时启用实验。公开夹具示例：

```bash
out=$(mktemp -d)
f=internal/eval/testdata
args=(eval --repo "$f/snapshot" --cases "$f/cases.jsonl" --as-of 2026-12-26T12:00:00+08:00 --split dev --redaction synthetic --format json)
go run ./cmd/knowblazer "${args[@]}" --experiment C --exp-anchor-min 2 --exp-anchor-coverage 0.5 --diagnostics "$out/diag.json" > "$out/exp.json"
go run ./cmd/knowblazer "${args[@]}" --experiment C --exp-anchor-min 2 --exp-anchor-coverage 0.5 --baseline "$out/exp.json"
go run ./cmd/knowblazer "${args[@]}" > "$out/off.json"
```

公开夹具只验证机制与保护行为，不计入真实 50 题成绩；真实 dev 对照、参数网格、失败方案与诊断保存在受控私人目录。禁用实验只需不启用开关或传 `--experiment off`，不修改任何生产默认路径。

## 隔离匹配实验开关（P0-03）

默认关闭；未传 `--match-config` 时 `eval`、`recall.Generate` 与 `recall.Observe` 的匹配、排名、展示、正文、成本与原有输出逐字节一致，当前报告 `Algorithm` 为 `9024662+scope-v1`（或与既有 `--experiment B` 组合时的 P0-02 标识）。该开关只显式启用 M1 完整技术标识符边界匹配、M2 复合词拆分归一化、M3 有限通用中英概念映射、M4 标题/正文/路径独立字段 BM25 权重；不修改全局分词、生产默认入口、来源优先级、MinScore、TopK 或裁剪，不联网、不调用外部模型。原始查询、路径、词项、正文与证据不会进入默认报告；只保存计数与分数的诊断仅在显式传入 `--diagnostics FILE` 时写受控私有文件，且诊断需要同时启用匹配或 P0-02 实验。

`--match-config FILE` 指向符合 Schema 1 的本地 JSON 配置（`version`、四个机制的 `enabled/weight`、`concepts.max_expansions/negation_guard`、`fields.path/title/body`、可审计的 `dictionary`）。配置文件经现有路径安全检查读取；缺失、符号链接、非法 JSON、未知字段、负权重、空映射或未启用任何机制都会明确报错（参数错误退出 2，读取失败退出 1），不静默回退。新匹配只允许单独组合（C 组，门控关闭）或与固定 B-max28 组合（D 组，`--experiment B --exp-max-score 28`）；与其他 `--experiment` 模式或非 28 阈值组合明确报错。C 与 D 使用完全相同匹配配置与门控前分数、准入、优先级和顺序；D 仅在门控前最高分严格小于 28 时整组拒绝，等于 28 保留。报告 `Algorithm` 为配置与词表摘要及门控后缀组合（`P0-03-<configHash16>-off|B28`），`Candidates.Score` 为实际最终分，`Admitted` 仍严格表示最终分达到最低分。

公开合成示例（不纳入真实 50 题；配置示例仅含通用合成词）：

```bash
out=$(mktemp -d)
mkdir -p "$out/repo/experience"
printf 'http_server synthetic example\n' > "$out/repo/experience/a.md"
printf '%s\n' '{"id":"demo","topic":"synthetic","split":"dev","scenario":"no_answer","project":"","query":"HTTPServer","accept":[],"forbid":[],"reason":"synthetic"}' > "$out/cases.jsonl"
cfg="$out/match.json"
cat > "$cfg" <<'JSON'
{"schema":1,"version":"demo-v1","mechanisms":{"identifiers":{"enabled":true,"weight":16},"compound":{"enabled":true,"weight":16},"concepts":{"enabled":true,"weight":16,"max_expansions":8,"negation_guard":true},"fields":{"enabled":true,"path":0.2,"title":0.3,"body":0.5}},"dictionary":{"version":"demo-dict","concepts":[{"id":"cache","aliases":["缓存","cache"]}]}}
JSON
args=(eval --repo "$out/repo" --cases "$out/cases.jsonl" --as-of 2026-12-26T12:00:00+08:00 --split dev --redaction synthetic --format json)
go run ./cmd/knowblazer "${args[@]}" --match-config "$cfg" > "$out/C.json"
go run ./cmd/knowblazer "${args[@]}" --match-config "$cfg" --experiment B --exp-max-score 28 > "$out/D.json"
go run ./cmd/knowblazer "${args[@]}" --match-config "$cfg" --baseline "$out/C.json"
```

真实 dev 对照、词表、配置网格、失败配置与诊断只保存在受控私人目录；公开夹具只验证机制、边界、配对与隐私行为。禁用新匹配只需不传 `--match-config`。

## P0-03B 与 P0-03C 隔离对照

以下两个开关只供显式匹配实验使用，均须指定 `--match-config`。省略这两个开关即可恢复原匹配实验。省略所有实验参数即可恢复生产基准。

- `--baseline-gate` 还要求 `--experiment B --exp-max-score 28`。F1 用原始 BM25 分独立构造通过最低分且按原优先级排序的前五。原池为空或其最高分低于 28 时拒绝整组，否则交付新匹配的结果。诊断中实验池的数量和分数来自原池，匹配诊断仍描述新池。报告算法后缀含 `F1-B28-v1`。原池门控可能让新命中的低分正例无法交付。
- `--suppress-superseded` 可单独启用或与 F1 合用。门控后仅以首位经验为更正依据，检查同文件的其他入选段落。要求来源时间严格更早、首个项目词相同、主题词重叠、最新声明显式替代旧用法、查询包含被否定的多词短语、旧分句肯定该用法。过滤后不从第六名补位。私有匹配诊断的 `Suppressed` 记录非零过滤数量，算法标识增加 `supersession-v1`。候选分和最低分准入不变。
- 该规则仅识别特定带时间来源行及英文声明的格式。时间来自来源文件名，首词及词汇重叠不能证明事实范围一致。历史意图识别有限，整段移除可能损失其他仍有效的信息。此实验不重写记忆，也不提供通用的过期治理保证。

沿用上节公开合成示例中的 Bash 变量，分别生成 F1、仅过滤和组合对照。

```bash
gate=(--experiment B --exp-max-score 28 --baseline-gate)
go run ./cmd/knowblazer "${args[@]}" --match-config "$cfg" "${gate[@]}" > "$out/F1.json"
go run ./cmd/knowblazer "${args[@]}" --match-config "$cfg" --suppress-superseded > "$out/SC.json"
go run ./cmd/knowblazer "${args[@]}" --match-config "$cfg" "${gate[@]}" --suppress-superseded --baseline "$out/SC.json" > "$out/SF.json"
go test ./internal/recall ./internal/eval -run 'Test(BaselineGate|Supersed|Supersession|DualGate)'
```

## P0-04 来源优先级实验

仅在 eval 显式指定 `--match-config` 时可以使用 `--source-order`。省略参数时沿用原优先级。三种模式都保留自动来源尾组，整理来源权重为 1，普通来源（例如 tooling、infra）用以下系数参与排序。

| 模式 | 普通来源权重 | 跨组并列 |
|---|---:|---|
| soft50 | 0.5 | 整理来源优先 |
| soft80 | 0.8 | 整理来源优先 |
| score | 1 | 整理来源优先 |

权重仅用于比较排序键，不改变 Candidates 的原分、最低分准入或 F1 原始门控池。相同来源层级沿用原排序。重排可能改变历史过滤所依据的首位来源，需逐题核对最终可见内容。Algorithm 单列模式及版本。以下命令接续前文的公开合成示例，保留一致的匹配、门控和过滤参数。

```bash
go test ./internal/recall ./internal/eval -run TestSourceOrder -count=1
for order in soft50 soft80 score; do
  go run ./cmd/knowblazer "${args[@]}" --match-config "$cfg" "${gate[@]}" --suppress-superseded \
    --source-order "$order" --baseline "$out/SF.json" > "$out/order-$order.json"
done
```

TestSourceOrderCLI 独立构造五条弱相关整理经验和强相关工具经验，检查工具经验能否从前五外升至第一，同时验证自动来源不会越级。合成测试不计入真实评估。

## P0-05 显式更正

在原有匹配配置和 `--suppress-superseded` 后追加 `--explicit-corrections`，保持原始来源排序。该选项不能与 `--source-order` 同用。可分别关闭门控和使用 `--experiment B --exp-max-score 28 --baseline-gate` 对照。

在原有过滤后检查剩余入选段落之间的更正关系。更正可排在旧结论之后。两段必须来自同文件并包含可解析的来源时间，项目首词相同且更正时间更晚。更正声明要明确撤回旧判断，查询与两段正文还需共享多个技术词。若同一更正指向多个可能目标，保留这些段落。仅过滤本次入选，不删除文件、不补位。私有匹配诊断中的 Corrected 记录新增移除段落数。

目前只覆盖特定中英文首句和 ASCII 项目标识。历史查询识别、同主题不同结论和来源日期均可能出错。公开测试用 `go test ./internal/recall ./internal/eval -run 'Test(ExplicitCorrection|SharedCorrectionAnchors)'`。

## P0-06 进程级试用与回退

默认关闭。CLI recall 与 MCP knowblazer_context 只读取启动进程传入的 `KNOWBLAZER_RECALL_TRIAL_JSON`。eval 不受它影响。仅接受冻结 M2M3M4 文件的 JSON 内容，去掉首尾空白后按 trial.go 中的摘要核验。不要传路径、私人问题或凭据。非空配置错误会明确报错。试用包含 F1-B28、两种更正过滤和原始来源排序。

仅在获准的受控环境中试用。以下示例要求 PROFILE 指向可信冻结配置，REPO 指向隔离测试库，BIN 指向验证过的构建。变量仅传给本次命令。不要在启用 shell 跟踪的环境里展开配置。

```bash
set -eu
profile=$(cat "${PROFILE:?}")
test -n "$profile"
KNOWBLAZER_RECALL_TRIAL_JSON="$profile" "${BIN:?}" recall --repo "${REPO:?}" --task "synthetic check"
unset profile
```

MCP 同理，仅由宿主在进程启动时传入，调用参数不能选配置。试用成功时 stderr 输出算法标识、选入数、显式更正数、裁剪标志和耗时。观察空结果率、纠错量和延时分位数，不能把空结果率直接解释为正确拒绝率。若出现错误抑制、异常延迟或配置错误，移除变量并重启进程，确认不再输出 recall_trial，再用相同输入核对默认结果。关闭试用恢复旧生产路径。无需改写记忆库。

## P1-02 Controlled replay

Use Python 3 and an isolated, read-only Knowblazer test repository with its
normal configuration marker. Use an absolute binary path and a trusted profile.
The script sends only dev queries on stdin to three new MCP processes in order.
It compares baseline and rollback packs after removing the generated timestamp
and prints aggregate measurements. No shell export or permanent change is needed.

```bash
bwrap --ro-bind / / --unshare-net python3 scripts/trial-replay.py \
  --binary "$BIN" --repo "$REPO" --cases "$CASES" --profile "$PROFILE"
```

The check uses the current clock and isolated XDG settings. Run away from
midnight with frozen inputs. Use eval with a fixed reference time for scoring.
The trial is experimental. Absolute score thresholds can suppress valid answers
on smaller collections. Keep it disabled by default.

参见[召回门控泛化实验](gate-generalization.md)，包含离线参数、独立套件和不启用结论。

[逐段可回答性实验](section-gate.md)记录了三种离线模式、盲测失败原因和复跑方法。

[Agent 事实级可回答性验证](fact-check/README.md)说明合成输入包、双条件对照和离线评分。
