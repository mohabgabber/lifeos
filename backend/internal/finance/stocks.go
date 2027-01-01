package finance

import (
	"regexp"
	"strings"
)

// DigitalAssets returns the supported USD pricing pairs. They are never
// exchange instruments accepted by brokerage orders or corporate actions.
func DigitalAssets() map[string]string {
	return map[string]string{"BTC": "Bitcoin", "ETH": "Ethereum", "SOL": "Solana", "XRP": "XRP", "ADA": "Cardano", "LTC": "Litecoin", "DOT": "Polkadot", "LINK": "Chainlink", "AVAX": "Avalanche", "BCH": "Bitcoin Cash",
		"DOGE": "Dogecoin", "ATOM": "Cosmos", "AAVE": "Aave", "UNI": "Uniswap", "ALGO": "Algorand",
		"XLM": "Stellar", "ETC": "Ethereum Classic", "FIL": "Filecoin", "NEAR": "NEAR Protocol", "COMP": "Compound",
		"SUI": "Sui", "ARB": "Arbitrum", "OP": "Optimism", "APT": "Aptos", "ICP": "Internet Computer",
		"GRT": "The Graph", "XTZ": "Tezos", "TRX": "TRON", "BAT": "Basic Attention Token",
		"QNT": "Quant", "CRV": "Curve DAO", "SNX": "Synthetix", "DASH": "Dash",
		"ZEC": "Zcash", "LDO": "Lido DAO", "USDC": "USD Coin", "USDT": "Tether USD", "DAI": "Dai",
	}
}

type Instrument struct {
	Market string
	Ticker string
}

func (r Record) Instrument() Instrument {
	if r.Market == "METALS" {
		return Instrument{r.Market, r.Kind + r.Purity}
	}
	return Instrument{r.Market, r.Ticker}
}

var (
	egxTicker = regexp.MustCompile(`^[A-Z0-9]{1,12}$`)
	usTicker  = regexp.MustCompile(`^[A-Z]{1,6}(\.[A-Z])?$`)
)

func normalizeTicker(market, ticker string) string {
	switch market {
	case "EGX":
		if strings.HasSuffix(ticker, ".EGX") {
			return strings.TrimSuffix(ticker, ".EGX")
		}
		return strings.TrimSuffix(ticker, ".CA")
	case "US":
		return strings.ReplaceAll(ticker, "-", ".")
	}
	return ticker
}

func (i Instrument) Valid(currency string) bool {
	switch i.Market {
	case "US":
		return currency == "USD" && usTicker.MatchString(i.Ticker)
	case "EGX":
		return currency == "EGP" && egxTicker.MatchString(i.Ticker)
	case "METALS":
		switch i.Ticker {
		case "gold18K", "gold21K", "gold24K", "silver925", "silver999":
			return currency == "EGP"
		}
	}
	return false
}

// StockQuote is a read-only projection for shares and metals. Price is absent
// if the service cannot supply a recent quote, even with a manual fallback.
// For metals, the dealer buys at Price per gram. SellPrice is used only
// for a holding explicitly tracked at reference value.
type StockQuote struct {
	Listing        string `json:"listing,omitempty"`
	ListingFrom    string `json:"listingFrom,omitempty"`
	SecurityID     string `json:"securityId,omitempty"`
	IdentityStatus string `json:"identityStatus,omitempty"`
	SessionDate    string `json:"-"`
	Status         string `json:"status"`
	Price          string `json:"price,omitempty"`
	SellPrice      string `json:"sellPrice,omitempty"`
	AsOf           string `json:"asOf,omitempty"`
	Source         string `json:"source,omitempty"`
}

func ValidStockPrice(s string) bool {
	price, err := number(s, 8)
	return err == nil && price.IsPositive()
}
