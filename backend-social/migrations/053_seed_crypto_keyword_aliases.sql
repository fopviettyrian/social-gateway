-- Migration 053: Seed crypto keyword aliases
-- Purpose: Insert initial crypto keyword mappings

INSERT INTO crypto_keyword_aliases (canonical, alias) VALUES
    -- Bitcoin
    ('btc', 'btc'),
    ('btc', 'bitcoin'),
    ('btc', 'btcusd'),
    ('btc', 'xbt'),
    ('btc', 'btc usd'),
    
    -- Ethereum
    ('eth', 'eth'),
    ('eth', 'ethereum'),
    ('eth', 'ethusd'),
    ('eth', 'eth usd'),
    ('eth', 'ether'),
    
    -- Solana
    ('sol', 'sol'),
    ('sol', 'solana'),
    ('sol', 'solusd'),
    ('sol', 'sol usd'),
    
    -- BNB (Binance Coin)
    ('bnb', 'bnb'),
    ('bnb', 'binance coin'),
    ('bnb', 'binance'),
    ('bnb', 'bnbusd'),
    ('bnb', 'bnb usd'),
    
    -- Cardano
    ('ada', 'ada'),
    ('ada', 'cardano'),
    ('ada', 'adausd'),
    ('ada', 'ada usd'),
    
    -- XRP (Ripple)
    ('xrp', 'xrp'),
    ('xrp', 'ripple'),
    ('xrp', 'xrpusd'),
    ('xrp', 'xrp usd'),
    
    -- Dogecoin
    ('doge', 'doge'),
    ('doge', 'dogecoin'),
    ('doge', 'dogeusd'),
    ('doge', 'doge usd'),
    
    -- Polkadot
    ('dot', 'dot'),
    ('dot', 'polkadot'),
    ('dot', 'dotusd'),
    ('dot', 'dot usd'),
    
    -- Polygon
    ('matic', 'matic'),
    ('matic', 'polygon'),
    ('matic', 'maticusd'),
    ('matic', 'matic usd'),
    
    -- Chainlink
    ('link', 'link'),
    ('link', 'chainlink'),
    ('link', 'linkusd'),
    ('link', 'link usd'),
    
    -- Litecoin
    ('ltc', 'ltc'),
    ('ltc', 'litecoin'),
    ('ltc', 'ltcusd'),
    ('ltc', 'ltc usd'),
    
    -- Avalanche
    ('avax', 'avax'),
    ('avax', 'avalanche'),
    ('avax', 'avaxusd'),
    ('avax', 'avax usd'),
    
    -- Shiba Inu
    ('shib', 'shib'),
    ('shib', 'shiba'),
    ('shib', 'shiba inu'),
    ('shib', 'shibusd'),
    
    -- Uniswap
    ('uni', 'uni'),
    ('uni', 'uniswap'),
    ('uni', 'uniusd'),
    ('uni', 'uni usd'),
    
    -- Cosmos
    ('atom', 'atom'),
    ('atom', 'cosmos'),
    ('atom', 'atomusd'),
    ('atom', 'atom usd')
ON CONFLICT (canonical, alias) DO NOTHING;
