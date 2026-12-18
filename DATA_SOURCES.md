# Data sources

Every network host the app contacts, why, and how risky it is for a public repo or a shipped product. CI (`tools/check_sources.sh`) fails when non-test Go code contacts a host that is not listed here, or one on the banned list below.

Ratings reflect a code read, not legal advice. Re-check each provider's current terms before shipping commercially.

| Rating | Meaning |
|---|---|
| **A** | Documented public API meant for third-party clients |
| **B** | Documented or free API with terms that limit redistribution or commercial use; read them before selling |
| **C** | Undocumented or scraped endpoint; may break or block us, terms usually personal-use only |
| **U** | User brings their own account, key or token; the app is only a client |

## Market data

| Host | Used for | Rating |
|---|---|---|
| `data-api.binance.vision`, `api.binance.com`, `fapi.binance.com`, `data.binance.vision`, `www.binance.com` | Binance spot, USD-M perps, history archive | A |
| `api.bybit.com`, `bybit.com` | Bybit spot and linear perps | A |
| `api.mexc.com`, `contract.mexc.com` | MEXC spot and perps | A |
| `www.okx.com` | OKX market data | A |
| `api.bitget.com`, `www.bitget.com` | Bitget market data | A |
| `www.bitstamp.net` | Bitstamp spot and perps | A |
| `www.deribit.com` | Deribit derivatives | A |
| `api.hyperliquid.xyz`, `app.hyperliquid.xyz` | Hyperliquid | A |
| `api.kraken.com`, `futures.kraken.com`, `pro.kraken.com` | Kraken | A |
| `api.coinbase.com`, `drb.coinbase.com`, `international.coinbase.com`, `www.coinbase.com` | Coinbase | A |
| `api.gateio.ws`, `www.gate.io` | Gate | A |
| `bin.bnbstatic.com` | Coin icons from Binance's own asset list | B |
| `biquote.io` | Forex, index and commodity CFD quotes (free API with docs) | B |
| `push2.eastmoney.com`, `push2his.eastmoney.com`, `quote.eastmoney.com`, `searchapi.eastmoney.com` | China A shares, Hong Kong, market map | C |
| `ifzq.gtimg.cn`, `web.ifzq.gtimg.cn`, `qt.gtimg.cn` | Tencent quotes as the Eastmoney fallback | C |
| `financialmodelingprep.com` | Company logos for tokenized stocks and stock perps (logo CDN, not quotes) | C |
| `api.shinnytech.com`, `auth.shinnytech.com`, `doc.shinnytech.com`, `www.shinnytech.com` | China futures through the user's own free Shinnytech account | U |
| `api-fxtrade.oanda.com`, `api-fxpractice.oanda.com`, `stream-fxtrade.oanda.com`, `stream-fxpractice.oanda.com` | Oanda forex with the user's own token | U |

## Trading and notifications (user-supplied credentials)

| Host | Used for | Rating |
|---|---|---|
| `demo-api.binance.com`, `demo-fapi.binance.com`, `demo-futures.kraken.com`, `api-testnet.bybit.com`, `api-testnet.gateio.ws`, `api.hyperliquid-testnet.xyz`, `api-testnet.gateapi.io` | Exchange demo and testnet trading | U |
| `api.telegram.org` | Optional alert delivery to the user's own bot | U |

## Banned hosts

These must never appear in non-test code. They were removed for terms-of-service reasons or are unofficial endpoints of a competitor.

- `tradingview.com` (scanner and logo CDN, removed in #2)
- `finance.yahoo.com` and `yahoo.com` feeds (removed in #5)
- `nasdaqtrader.com`, `nseindia.com`, `cboe.com`, `sinajs.cn`, `naver.com` (served only the Yahoo markets, removed in #5)

## Adding a source

1. Read the provider's terms and API docs, and rate it above.
2. Add its hosts to a table here in the same PR as the code.
3. Prefer an A-rated documented API. C-rated sources need an explicit reason in the PR.
4. Never send spoofed `Origin` or `Referer` headers, or sign in as another product.
