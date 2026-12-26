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

报告区分四类版本：Algorithm 是召回算法基线提交（当前 9024662）；Evaluator 是评估器版本，未提交或无法确认干净构建后缀为 `+uncommitted`，正式冻结后为 `P0-01-v1@<提交>`；Scoring 是计分规则版本；Schema 是报告结构版本。正式冻结后在干净工作树上执行 `go build -o /path/to/knowblazer ./cmd/knowblazer`，Go 构建信息会记录提交；也可显式固定提交号：`go build -ldflags "-X github.com/knowblazer/knowblazer/internal/eval.evaluatorCommit=$(git rev-parse HEAD)" -o /path/to/knowblazer ./cmd/knowblazer`。不得手工填写未经核实的提交号。修改评估器语义时递增 P0-01-vN，修改计分时递增 Scoring。CLI 完成返回 0，输入或可比性错误返回 2，读取或运行失败返回 1。检查退出码时用编译后的程序，go run 会包装非零退出码。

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
