package market

// ZhNames are the Chinese names, and their pinyin a syllable a word, of
// coins and of what Binance's TradFi perpetuals trade other than US stocks
// (those go by Popular's names and Eastmoney's): Korean and Hong Kong
// shares, metals, oil, the companies not yet listed. The search finds the
// pairs and perpetuals of a code by these names: 比特币 BTCUSDT, 海力士
// SKHYNIXUSDT.P. The first name is the one shown.
var ZhNames = map[string]struct{ Zh, Py string }{
	// Coins.
	"BTC":  {"比特币", "bi te bi"},
	"ETH":  {"以太坊", "yi tai fang"},
	"BNB":  {"币安币", "bi an bi"},
	"SOL":  {"索拉纳", "suo la na"},
	"XRP":  {"瑞波币", "rui bo bi"},
	"DOGE": {"狗狗币", "gou gou bi"},
	"ADA":  {"艾达币", "ai da bi"},
	"TRX":  {"波场", "bo chang"},
	"LTC":  {"莱特币", "lai te bi"},
	"DOT":  {"波卡", "bo ka"},
	"SHIB": {"柴犬币", "chai quan bi"},
	"BCH":  {"比特币现金", "bi te bi xian jin"},
	"ETC":  {"以太经典", "yi tai jing dian"},
	"AVAX": {"雪崩", "xue beng"},
	"FIL":  {"文件币", "wen jian bi"},

	// Metals and energy.
	"XAU":    {"黄金", "huang jin"},
	"XAG":    {"白银", "bai yin"},
	"XPT":    {"铂金", "bo jin"},
	"XPD":    {"钯金", "ba jin"},
	"COPPER": {"铜", "tong"},
	"CL":     {"WTI原油 原油", "yuan you"},
	"BZ":     {"布伦特原油 原油", "bu lun te yuan you"},
	"NATGAS": {"天然气", "tian ran qi"},

	// Korean shares.
	"SKHYNIX":       {"SK海力士 海力士", "hai li shi"},
	"SAMSUNG":       {"三星电子 三星", "san xing dian zi"},
	"SAMSUNGEM":     {"三星电机", "san xing dian ji"},
	"HYUNDAI":       {"现代汽车", "xian dai qi che"},
	"HANMI":         {"韩美半导体", "han mei ban dao ti"},
	"LGELECTRONICS": {"LG电子", "dian zi"},
	"KODEX200":      {"韩国200ETF", "han guo"},
	"CSOPSKHYNIX2L": {"二倍做多海力士", "er bei zuo duo hai li shi"},
	"CSOPSAMSUNG2L": {"二倍做多三星", "er bei zuo duo san xing"},

	// Hong Kong's, and China's.
	"HK0700":   {"腾讯控股 腾讯", "teng xun kong gu"},
	"TENCENT":  {"腾讯", "teng xun"},
	"HK1810":   {"小米集团 小米", "xiao mi ji tuan"},
	"HK0992":   {"联想集团 联想", "lian xiang ji tuan"},
	"HK0625":   {"希音", "xi yin"},
	"BYD":      {"比亚迪", "bi ya di"},
	"MEITUAN":  {"美团", "mei tuan"},
	"KUAISHOU": {"快手", "kuai shou"},
	"POPMART":  {"泡泡玛特", "pao pao ma te"},
	"GIGADEV":  {"兆易创新", "zhao yi chuang xin"},
	"ZHONGJI":  {"中际旭创", "zhong ji xu chuang"},
	"MINIMAX":  {"稀宇科技 MiniMax", "xi yu ke ji"},
	"ZHIPU":    {"智谱", "zhi pu"},
	"CXMT":     {"长鑫存储 长鑫", "chang xin cun chu"},
	"UNITREE":  {"宇树科技 宇树", "yu shu ke ji"},
	"MOONSHOT": {"月之暗面", "yue zhi an mian"},
}

// Popular are the US stocks and ETFs looked up most, by people in China not
// least, with the Chinese names they go by and those names' pinyin, a
// syllable a word: the search finds the perpetuals and tokenized stocks the
// crypto exchanges list on them by those names, typed or spelled (ywd,
// yingweida: 英伟达 NVDAUSDT.P).
var Popular = []struct{ Code, Zh, Py string }{
	{"NVDA", "英伟达", "ying wei da"}, {"TSLA", "特斯拉", "te si la"}, {"AAPL", "苹果", "ping guo"}, {"SPY", "标普500ETF", "biao pu"}, {"QQQ", "纳指100ETF", "na zhi"},
	{"MSFT", "微软", "wei ruan"}, {"AMZN", "亚马逊", "ya ma xun"}, {"META", "脸书 Meta", "lian shu"}, {"GOOGL", "谷歌", "gu ge"}, {"GOOG", "谷歌C", "gu ge"},
	{"AMD", "超威半导体", "chao wei ban dao ti"}, {"AVGO", "博通", "bo tong"}, {"TSM", "台积电", "tai ji dian"}, {"PLTR", "帕兰提尔", "pa lan ti er"}, {"MSTR", "微策略", "wei ce lve"},
	{"COIN", "Coinbase", ""}, {"NFLX", "奈飞", "nai fei"}, {"BABA", "阿里巴巴", "a li ba ba"}, {"PDD", "拼多多", "pin duo duo"}, {"JD", "京东", "jing dong"},
	{"BIDU", "百度", "bai du"}, {"NIO", "蔚来", "wei lai"}, {"LI", "理想汽车", "li xiang qi che"}, {"XPEV", "小鹏汽车", "xiao peng qi che"}, {"BILI", "哔哩哔哩 B站", "bi li bi li"},
	{"NTES", "网易", "wang yi"}, {"TME", "腾讯音乐", "teng xun yin yue"}, {"FUTU", "富途", "fu tu"}, {"TCOM", "携程", "xie cheng"}, {"BEKE", "贝壳", "bei ke"},
	{"ZTO", "中通快递", "zhong tong kuai di"}, {"YUMC", "百胜中国", "bai sheng zhong guo"}, {"BRK-B", "伯克希尔", "bo ke xi er"}, {"JPM", "摩根大通", "mo gen da tong"}, {"V", "维萨 Visa", "wei sa"},
	{"MA", "万事达", "wan shi da"}, {"LLY", "礼来", "li lai"}, {"UNH", "联合健康", "lian he jian kang"}, {"XOM", "埃克森美孚", "ai ke sen mei fu"}, {"WMT", "沃尔玛", "wo er ma"},
	{"COST", "好市多 Costco", "hao shi duo"}, {"INTC", "英特尔", "ying te er"}, {"ORCL", "甲骨文", "jia gu wen"}, {"QCOM", "高通", "gao tong"}, {"MU", "美光", "mei guang"},
	{"ARM", "安谋", "an mou"}, {"SMCI", "超微电脑", "chao wei dian nao"}, {"ASML", "阿斯麦", "a si mai"}, {"CRM", "赛富时", "sai fu shi"}, {"ADBE", "奥多比", "ao duo bi"},
	{"HOOD", "罗宾汉", "luo bin han"}, {"UBER", "优步", "you bu"}, {"ABNB", "爱彼迎", "ai bi ying"}, {"DIS", "迪士尼", "di shi ni"}, {"NKE", "耐克", "nai ke"},
	{"KO", "可口可乐", "ke kou ke le"}, {"PEP", "百事", "bai shi"}, {"MCD", "麦当劳", "mai dang lao"}, {"SBUX", "星巴克", "xing ba ke"}, {"BA", "波音", "bo yin"},
	{"GS", "高盛", "gao sheng"}, {"MS", "摩根士丹利", "mo gen shi dan li"}, {"BAC", "美国银行", "mei guo yin hang"}, {"C", "花旗", "hua qi"}, {"PYPL", "贝宝 PayPal", "bei bao"},
	{"F", "福特", "fu te"}, {"GM", "通用汽车", "tong yong qi che"}, {"RIVN", "Rivian", ""}, {"SOFI", "SoFi", ""}, {"CRWD", "CrowdStrike", ""},
	{"VOO", "先锋标普500ETF", "xian feng biao pu"}, {"IWM", "罗素2000ETF", "luo su"}, {"DIA", "道指ETF", "dao zhi"}, {"TQQQ", "三倍做多纳指", "san bei zuo duo na zhi"}, {"SQQQ", "三倍做空纳指", "san bei zuo kong na zhi"},
	{"SOXL", "三倍做多半导体", "san bei zuo duo ban dao ti"}, {"SOXS", "三倍做空半导体", "san bei zuo kong ban dao ti"}, {"SMH", "半导体ETF", "ban dao ti"}, {"ARKK", "方舟创新ETF", "fang zhou chuang xin"}, {"GLD", "黄金ETF", "huang jin"},
	{"SLV", "白银ETF", "bai yin"}, {"TLT", "20年美债ETF", "nian mei zhai"}, {"UVXY", "恐慌指数ETF", "kong huang zhi shu"}, {"KWEB", "中概互联网ETF", "zhong gai hu lian wang"}, {"FXI", "中国大盘股ETF", "zhong guo da pan gu"},
	{"YINN", "三倍做多中国", "san bei zuo duo zhong guo"}, {"IBIT", "比特币ETF", "bi te bi"}, {"ETHA", "以太坊ETF", "yi tai fang"}, {"XLK", "科技ETF", "ke ji"}, {"XLF", "金融ETF", "jin rong"},
	{"XLE", "能源ETF", "neng yuan"}, {"SNDK", "闪迪", "shan di"}, {"SKHY", "SK海力士 海力士", "hai li shi"}, {"WDC", "西部数据", "xi bu shu ju"}, {"STX", "希捷科技 希捷", "xi jie ke ji"},
}
