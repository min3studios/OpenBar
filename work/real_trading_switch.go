package main

import (
	"errors"

	"candle/lang"
)

// realTradingEnabled is the one switch for the inherited exchange-trading
// feature: the Tools menu entries, the favorites bar button, the live trading
// bar, the order path, the strategy-to-exchange bridge and every read of the
// saved API accounts. It is a variable only so tests can flip it; no setting,
// file or flag turns it on. Flip it to true when our own integration ships.
var realTradingEnabled = false

// errRealTradingOff is what every guarded trading entry reports while the
// switch is off.
func errRealTradingOff() error { return errors.New(lang.T("真实交易已停用")) }
