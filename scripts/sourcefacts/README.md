# 版本固定的工程路径证据

这个离线实验命令只读取本地 Knowblazer Git 提交。它不会更改 recall、写入记忆库或调用模型。从项目根目录运行以下示例，排除正在编辑的 index 包。

```bash
go run ./scripts/sourcefacts -repo . \
  -commit "$(git rev-parse '4d1a6a7^')" -exclude index \
  -query 'Search should filter archived auto experience'
```

返回的 Commit 是调用者指定的完整小写 SHA。每个 Fact 包含 File、物理行号 Line、该文件原始 Git blob 内容的 SHA256、根变量名 Base 和相对路径 Path。消费方只应在同一快照复用。工作区有修改时要检查对应文件摘要，摘要不符就丢弃旧证据。给定新任务或新提交，应重新运行命令。无匹配时 Facts 为 []，应跳过注入。

提取范围固定为 internal 下 capture、consolidate、mcp、cli、recall、index 和 setup 的同名 Go 主文件。只处理以 repoRoot 或 workspace 为首参数、其余参数全是静态安全路径段的 filepath.Join。路径或文件名精确出现，或至少两个不同的长度不少于四的路径段在英文查询中出现时才选取。按根变量和路径去重。一个裸目录名不足以构成证据。工具不处理中文分词、动态路径、别名导入或完整调用链。

结果只证明源代码中有这个表达式。即使有路径证据，也需独立确认状态语义、执行条件、项目范围以及目标文件是否存在。只在可信本地仓库使用，文件名也可能敏感。运行测试用 go test -count=1 ./scripts/sourcefacts。

## 复用前校验

将首次命令的标准输出原样保存到受控目录。再次运行相同命令并加上 `-verify /path/to/packet.json`，会用指定提交重新计算并逐字节比较结果，忽略首尾空白。校验通过才输出。改变提交、修改记录或重新排版都会导致校验失败。该功能校验提交快照，不校验工作树。命令不会自动判定新旧任务的业务语义是否一致。

## 跨文件调用位置

以下两次查询分别定位同一历史提交中入口和下游的扫描器。从仓库根目录执行。

```bash
sha=$(git rev-parse '4ec0f98^')
args=(-commit "$sha" -query remember -from mcp.Serve -method knowblazer_remember -to bufio.NewScanner)
go run ./scripts/sourcefacts "${args[@]}"
go run ./scripts/sourcefacts "${args[@]}" -via mcp.rememberText
```

Chain 是按源代码顺序搜索得到的一条最短静态路径。每条边附调用方文件、物理行号和文件摘要。指定 via 时分别查找两段路径。未找到时省略 Chain，不得推断不存在运行时调用。路径事实 Facts 与 Chain 独立，不能用其中一种推断另一种。

调用图额外读取 scan、projectmap、textutil 的同名主文件。范围限同文件普通函数、显式内部包引用、bufio 和特定 MCP Server 指针调用。直接 MCP 请求可用 method 约束 handle 和 directToolResult 的分支。未分析闭包、动态派发、工具启用状态、构建标签和完整控制流。该工具供受信任的 Knowblazer 历史快照离线排查使用。调用图不会自行发现正确的入口、终点或中间节点。

Scope 绑定查询原文、排除包、入口、必经节点、终点和请求方法。旧格式记录必须重新生成。校验时需重复传入这些参数。排除包会同时从调用图中移除。

## 控制搜索次数

search_budget.py 提供实验驱动使用的 SearchBudget。每题创建实例，调用 request(term, lookup)，lookup 应采用大小写不敏感的字面搜索。默认最多两次实际检索。空白结果标记为 empty，大小写和首尾空白归一后相同的检索词直接停止，预算用尽后也停止。调用方应在 stop 为真时只允许交付或明确放弃，不能把空结果解释为全局不存在。该组件不改变生产 CLI 或 MCP。

```bash
go test -count=1 ./scripts/sourcefacts
python3 -m unittest discover -s scripts/sourcefacts -p 'test_*.py'
```

## 按需提供一处调用证据

离线 Python 驱动可以用 demand.py 把一处调用位置附到已有检索反馈。每题新建 Demand 和 SearchBudget。正常命中、重复搜索、无效搜索和预算耗尽不会启动提取器。只有搜索返回 empty 且搜索词是合法函数名，或调用者显式 request 时才尝试读取。每题最多一次提取，第一次尝试未匹配也会消耗机会。不要在普通任务开始时预先索取。

在项目根目录执行以下示例。它针对一个历史版本中已知的下游扫描器，使用临时构建的本地二进制，不安装程序。

```bash
(
  set -eu
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  go build -o "$tmp/sourcefacts" ./scripts/sourcefacts
  PYTHONPATH=scripts/sourcefacts python3 - "$tmp/sourcefacts" "$(git rev-parse '4ec0f98^')" <<'PY'
import sys
from demand import Demand, source_loader
load = source_loader(sys.argv[1], ".", sys.argv[2], "remember",
                     "mcp.Serve", "bufio.NewScanner",
                     via="mcp.rememberText", method="knowblazer_remember")
gate = Demand(load)
print(gate.offer("request", "bufio.NewScanner"))
PY
)
```

实际检索时调用 search_feedback(budget, gate, term, lookup)，将返回值中的 hint 合并到现有反馈，保留原始 status、result 和 stop。不要为提示额外创建模型请求。lookup 必须执行大小写不敏感的字面检索。符号匹配则遵循 Go 大小写。函数名有歧义时使用完整限定名。优先返回进入该函数的一条边，保留源文件和物理行号。默认最多 180 个 UTF-8 字节，超长不截断，直接省略。无调用链、匹配不唯一、版本校验失败或提取超时同样返回空串。source_loader 的 saved 参数可以指定原始校验记录。只有传入可信的本地 sourcefacts 二进制和受控仓库时才使用。

## 分级限制搜索和本地补丁检查

effort.py 是离线评估驱动的 Python 组件。每题使用独立的 Policy、SearchBudget 和 Demand。所有模型调用沿用 high。按提供给模型的不同源码行号计数，行数仅用来估计上下文规模。

|可见行数|搜索上限|停止规则|
|---|---|---|
|1–64|0|只允许给出补丁或放弃|
|65–128|1|第一次检索后结束搜索|
|129 以上|2|首次有效定位、无效或重复请求、已报用量达到 5,500 Token 时提前结束搜索|

Policy.search 接收本轮已返回的 totalTokens，内部累加。短档不搜索，中档最多一次，所以只有长档的用量阈值能进一步减少轮次。精确函数声明、完整引号中的字面值或已校验的调用提示视为已定位。普通子串命中不足以触发这一条件。stop 为真后，驱动应关闭检索并只接收最终补丁或放弃。驱动不能在请求发出后限制其内部推理长度，也不保证单次或累计 Token 上限。

模型返回一个 JSON 对象，edits 为非空数组。每项 start 和 end 是原文件中从 1 开始的闭区间，code 是替换文本。允许单个 JSON 代码块。多动作、多对象、重复键、重叠编辑和不可见行编辑都会被拒绝。

```python
from effort import Policy, repair
from search_budget import SearchBudget

# visible 是展示给模型的原始行号集合。gate 是本题的 Demand 实例。
policy = Policy(len(visible))
budget = SearchBudget()
if not policy.stopped:
    decision = policy.search(budget, gate, term, lookup, turn_tokens)
    # 只将 result 和 hint 附在本次反馈；stop 后禁止继续搜索。
candidate, tag = repair(original_go_text, model_reply, visible)
```

patch 先在内存中校验，再使用 gofmt 解析并格式化完整候选文件。repair 对一种额外错误提供修复：完整函数或循环替换的最后一行和紧邻的原文下一行都是相同的闭合括号，函数要求顶格，循环要求循环头原样保留且缩进与其闭合括号一致，原补丁语法不通过、只有一处候选且下一行可见。只移除提议文本末尾的一个括号并重新检查。无法确定时抛出 ValueError，不猜测行号，不向模型追问。gofmt 可能格式化未编辑部分，调用者应审阅差异并在隔离副本编译、测试。整个模块不会落盘、安装程序或提交代码。

## 按原文定位与整批发布

anchored.py 面向离线 Go 候选快照。调用 publish(snapshot, parent, selected, edits, validate) 时使用以下输入。

- snapshot 是受控代码快照的相对路径到 bytes 的映射。不要传入工作区根目录或私人笔记。parent 是调用方私有的输出目录。
- selected 将每个允许修改的 Go 路径映射到原文件的 SHA-256 十六进制字符串和允许区间列表。区间以 UTF-8 解码后的 Python 字符计，从零起，左闭右开。区间应由驱动从原快照计算，禁止由模型声明。
- edits 是 file、old、new 三字段的替换列表。old 必须在整份原文件中精确出现一次并完整落入允许区间。不做空白归一、偏移推测或近似匹配。同一文件的替换不能重叠。每个选中文件都要有实际改动。
- validate 接收临时目录，必须由可信驱动在隔离的只读环境运行编译和公开行为测试。全部通过时返回 True，其他结果或异常均阻止发布。模型生成的 Go 是不可信代码，不能在宿主机直接运行。

检查先在内存中完成，gofmt 会格式化候选文件。生成候选后再检查测试是否改变文件。消费者只能读取函数成功返回的 ready 目录，禁止消费 staging。发布是同一文件系统内一次目录改名，未就地修改原工作树，不替代 Git 事务，也不提供断电持久性。强制终止可能留下未发布的 staging 目录。输出目录和回调必须可信，不能与不受信任的进程共享写权限。

## 分层定位与缩进回退

离线驱动可选用 navigation.py。Index(catalog, task) 接收可信驱动生成的目录，键为唯一正整数的十进制字符串，值为路径、函数名和原文组成的三元组。首轮列出每个文件，按英文标识符与任务的交集筛选最多四个函数，正文词重叠只辅助排序。纯中文任务可能只能看到文件名。locate(index, ask) 调用 ask(listing, may_expand, retry)，最多展开一次，每轮格式错误最多重问一次。驱动应记录所有轮次成本，重问时只重发原任务、索引和格式要求。模型不得执行工具。

回复格式为 {"edit":[1],"read":[2]}，最多五个不同的可见函数。首次可改回 {"expand":[1]} 请求 G1 的完整列表。驱动从可信目录建立 selected，使用 checked_request(ask, parse) 和 patch(text, selected) 检查补丁结构。此处 ask 只接收 retry。编译失败、测试失败或锚点不匹配均不触发重问。

仅在可信且语法有效的 Go 原文上调用 align(source, old, scopes)，将结果作为 old 传入 anchored.publish。精确匹配优先。找不到时仅放宽多行锚点续行的空格和制表符缩进，拒绝空行、歧义、越界、原始字符串和块注释内的回退。new 保持原样。必须保留 publish 的完整验证及只读隔离测试。

## 可选编辑、调用点和预算

原有 patch(text, selected) 仍要求每个文件都有修改。新流程中驱动调用 scoped_patch(text, allowed, required=mandatory)，将返回的文件子集和 edits 一起传给 publish。allowed 只能来自已获准编辑的函数，必改路径由驱动提供，空元组表示没有预设必改文件。补丁仍须非空。只读函数不能升级为可编辑函数，同文件中越界的锚点仍由 publish 拒绝。使用 checked_request 时文件越权直接终止，不重问。

CallIndex 可替换 Index。在任务词命中时，首轮候选最多附带三个相关调用名。箭头表示函数体中的词法调用线索。它会略过引号、原始字符串与注释，但不解析别名、类型、动态派发或跨包符号绑定，也可能将类型转换识别为调用。目录由可信驱动生成，只能包含已允许交给模型的代码。

每题新建一个 Budget(total, patch_limit, max_calls=5, max_bytes=32000)。每次调用包括展开和格式重试都走 request(phase, prompt, send)，phase 为 locate 或 patch，prompt 应包含系统指令和实际输入。send(remaining) 应在供应商请求中设置输出上限，并返回文本和含缓存、推理的实际 token 总数。先计费再解析。整题与补丁额度是响应后的验收上限，最后一次请求可能超支。超限、计量缺失或发送异常后不得使用候选或继续请求。不要把字节数当成 token 数。BudgetStop 直接终止，禁用结果驱动的重试。

## 函数相关性与编辑授权

authority.py 是离线驱动可选的补丁审核步骤。它不访问工作树，不持久化许可。可信驱动为每个函数构造 Function(path, sha, start, end)。sha 是原文件 bytes 的 SHA-256，区间是完整函数在解码后原文中的字符偏移，左闭右开。必须由可信目录提供准确且不重叠的区间。模型输出永远不能定义区间、摘要或授权策略。

1. 用 relevant(raw, visible, groups) 校验 {"relevant":[1,2]} 或首轮展开请求。最多五个可见 ID。相关性只决定展示哪些函数。
2. 用实际展示的函数构造 shown。驱动根据事先确定的任务授权独立定义 granted 和 reviewable。前者已允许编辑，后者允许提出申请。其余一律只读。模型曾将某个函数视为辅助信息，本身不能作为许可。明确只读的函数不可放入 reviewable。
3. 调用 resolve(raw, snapshot, shown, granted=granted, reviewable=reviewable, required=mandatory, approve=review)。mandatory 是必须修改的函数集合，默认空。按原文唯一锚点核对每项修改，禁止越界、重叠、过期摘要及未展示文件。任一项不合格则整批拒绝。
4. 有待审核函数时，review 只接收一次不可变 Request，包含本次申请的函数集合及整份补丁的路径和新旧文本。仅明确返回 True 才能继续。没有回调时拒绝。不得把本次批准缓存为后续写权限。回调由可信驱动提供，不能交给补丁生成模型自行批准。
5. 将返回的 scopes 和 edits 原样传入 anchored.publish，保留原文摘要检查、隔离编译与行为测试。拒绝时不得再次调用模型扩大权限。仅用 resolve 校验不了 Go 语义或格式化副作用，验收还需检查最终差异。函数区间限制适用于替换的原文，不能替代执行沙箱。

兼容旧流程时，仅在原先的 read 表示模型预测的辅助上下文、且任务授权明确允许复核时，才可将对应函数提交给独立审核。无需重写模型补丁。若原策略规定只读，必须维持只读。
