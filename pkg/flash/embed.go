package flash

import _ "embed"

// Yanlong1SWF is the embedded built-in Flash ROM: 《炎龙传说 1.0》.
//
//go:embed assets/yanlong1.swf
var Yanlong1SWF []byte

// GoldMinerSWF is the embedded built-in Flash ROM: 《黄金矿工》中文版.
//
//go:embed assets/goldminer.swf
var GoldMinerSWF []byte
