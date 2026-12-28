# DCP lightness on a cheap WooCommerce host

WordPress and WooCommerce on PHP-FPM, one vCPU and 512 MB; MariaDB on 256 MB; 200 products. Each cell: the median of its runs, read inside PHP (CPU of that request, user and system) and on the wire (bytes both ways, HTTP headers included, no TLS: TLS costs every protocol the same).

## One request

Each cell: CPU ms · database queries · bytes · requests.

| | DCP | DCP, public read plain | UCP REST | UCP REST signed | ACP | ACP signed | MCP | 
|---|---|---|---|---|---|---|---|
| First contact (document, then one product) | 126.3 · 111 · 21.6 kB · 2 | n/a | 107.2 · 110 · 2.8 kB · 2 | n/a | n/a | n/a | 161.7 · 162 · 4.9 kB · 3 | 
| Hourly refresh of the document | 66.8 · 54 · 737 B · 1 | n/a | 53.0 · 52 · 1.2 kB · 1 | n/a | n/a | n/a | n/a | 
| Catalog search (10 results) | 58.4 · 75 · 7.7 kB · 1 | 59.3 · 71 · 14.2 kB · 1 | 59.3 · 70 · 8.5 kB · 1 | 60.7 · 70 · 8.8 kB · 1 | n/a | n/a | 59.5 · 70 · 13.9 kB · 1 | 
| One product | 54.1 · 63 · 2.1 kB · 1 | n/a | 53.8 · 58 · 1.7 kB · 1 | 54.3 · 58 · 2.0 kB · 1 | n/a | n/a | 55.2 · 58 · 2.3 kB · 1 | 
| Order status | 67.5 · 81 · 6.4 kB · 1 | n/a | 56.3 · 73 · 1.1 kB · 1 | 56.8 · 73 · 1.3 kB · 1 | n/a | n/a | 56.0 · 73 · 1.7 kB · 1 | 
| A checkout ready to pay (2 lines, buyer, address) | 164.7 · 276 · 11.9 kB · 1 | n/a | 131.3 · 321 · 3.7 kB · 2 | 132.0 · 321 · 4.4 kB · 2 | 76.0 · 259 · 2.1 kB · 1 | 76.7 · 259 · 2.2 kB · 1 | 75.4 · 256 · 2.7 kB · 1 | 

**DCP's own part** (DCP's CPU less plain MCP's for the same store work): search -1.1 ms (-2%), get -1.0 ms (-2%), status +11.5 ms (+21%), journey +89.4 ms (+119%).

## A day of 1.00 million store operations

The mix of Sefid's real calls to an online bookshop (48% search, 12% one product, 38% order status, 2% a checkout); 100 agent identities; 4 operations per conversation; peak hour 2.5 times the average; a vCPU run at 70% at the peak.

| | HTTP requests | CPU hours | Bandwidth | vCPUs at the peak hour | Rows the protocol leaves in the database by the day's end |
|---|---|---|---|---|---|
| DCP | 1.00 million | 17.7 | 6.6 GB | 2.7 | 2.16 million |
| UCP REST | 1.02 million | 16.4 | 4.8 GB | 2.5 | 80 thousand |
| UCP REST signed | 1.02 million | 16.7 | 5.1 GB | 2.5 | 80 thousand |
| MCP | 1.50 million | 23.5 | 8.3 GB | 3.5 | 0 |

## A day of 10.00 million store operations

The mix of Sefid's real calls to an online bookshop (48% search, 12% one product, 38% order status, 2% a checkout); 100 agent identities; 4 operations per conversation; peak hour 2.5 times the average; a vCPU run at 70% at the peak.

| | HTTP requests | CPU hours | Bandwidth | vCPUs at the peak hour | Rows the protocol leaves in the database by the day's end |
|---|---|---|---|---|---|
| DCP | 10.00 million | 176.4 | 66.3 GB | 26.3 | 21.60 million |
| UCP REST | 10.20 million | 163.6 | 47.8 GB | 24.4 | 800 thousand |
| UCP REST signed | 10.20 million | 166.4 | 50.7 GB | 24.8 | 800 thousand |
| MCP | 15.00 million | 235.0 | 83.2 GB | 35.0 | 0 |

## What one vCPU answers in a day

| | Store operations a day, one vCPU |
|---|---|
| DCP | 380 thousand |
| UCP REST | 410 thousand |
| UCP REST signed | 403 thousand |
| MCP | 286 thousand |

Runs per cell: 200 (first contacts: 60). Raw numbers beside this file (light-raw-*.json).

