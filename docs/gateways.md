# How to connect a service that receives money

*[Em português](./gateways.pt-BR.md)*

This guide is for who wants agencies to receive through another service, such as a bank or a payment company. The code that does it is a small module called a **connector**. It follows [`modules/examplepay`](../modules/examplepay), a connector that works, for a service that does not exist, and that you can copy. The general guide is [How to create a module](./modules.md).

## Before you start

- **You need a written permission.** Core MKT is not open source: its [license](../LICENSE) does not let anybody run it, even for a test, nor compile a module with it, before the owner agrees in writing. Ask in an [issue](https://github.com/adrianofreires/core-mkt/issues) first.
- **You need a test environment of the service**, with a key that receives no real money. Without one, nobody can prove that the connector works.
- **Check that the service fits.** The table says what a connector does alone, and what needs a change in the Core before.

| A connector does it alone | It needs a change in the Core first |
| --- | --- |
| Pix, boleto, and card | Another way to pay, such as SEPA or a wallet |
| A card on the page of the service, by a link | The fields of the card inside the page of the agency. Today the Core draws only the form of Stripe |
| One key, sent in a header | A login of the person (OAuth), a certificate, or a signature of each request |
| Requests and answers in JSON, or forms in the request | XML, or files |
| A warning signed in a header | A service that never warns, because the client would wait for up to an hour |
| Giving money back to who paid | Any other request that sends money. The Core never makes one |

## What each side does

| The connector says | The Core does |
| --- | --- |
| The two addresses of the service, and where the key goes | Keeps the key encrypted. Your code never sees it |
| What to ask, and how to read each answer | Makes the requests, with a time limit, only to those addresses |
| Whether a warning came from the service | Receives it, and asks the service what really happened |
| The texts, in English and in Portuguese | Draws the settings, the page where the client pays, and the e-mails |
| | Registers the payment, the fee, and the refund in the finances |
| | Lets the agency choose who receives each way, for each company and currency |

So a connector has no table, no screen, and no route. It is one file of Go, its test, `module.json`, and the texts.

## Step by step

### 1. Copy the example

You need the [local development](../README.md#local-development) running. In this guide the new service is `mybank`:

```bash
cp -r modules/examplepay modules/mybank
mv modules/mybank/examplepay.go modules/mybank/mybank.go
mv modules/mybank/examplepay_test.go modules/mybank/mybank_test.go
grep -rl examplepay modules/mybank | xargs sed -i 's/examplepay/mybank/g'   # On a Mac: sed -i ''
```

The texts still say Example Pay: step 6 changes them.

Add it to [`modules.yaml`](../modules.yaml), as the [general guide](./modules.md#2-start-from-the-example) shows, and run `go generate ./bootstrap`. The connector may also live in another repository: `source` is then the path of its Go package.

### 2. Describe the service

`Gateways()` returns an `sdk.Gateway`. Start with what does not change: the name, the currencies, the ways to pay, and the two addresses, `Live` and `Test`.

- `IsTest` says whether a key is of the test environment. When you cannot tell, answer yes.
- `Sign` gives the header with the key. **Never put the key in an address or in a body.**
- `OnlyToday` is for a service that knows no discount, fine, or interest. The Core then asks for the amount of each day.
- `NeedsDocument` is for a service that refuses a client without a tax number.

### 3. Write the functions

| Function | What it does |
| --- | --- |
| `Account` | Says whose key it is, so that the person sees the name before they connect it |
| `Listen`, `Hears`, `Deafen` | Ask the service for warnings, check that it still sends them, and end them |
| `Warned` | Checks the signature of a warning, and returns the ID of the charge, and nothing else |
| `Payer` | Registers the client, or returns an empty text |
| `Charge` | Creates the charge. Send `Ref` as your reference, and return the ID of the service |
| `Find` | Reads the charge again. **Everything that the Core registers comes from here** |
| `Cancel` | Ends a charge that nobody paid |
| `Show` | Gives the client the code, the number, or the link to pay |
| `Refund` | Gives money back. A person asked for it, and the Core asks only once |

Three more are optional: `Ready` says what the account of the agency still lacks, `Inside` has the form of the card inside the page, and `Again` charges the next invoices of who allowed it. Leave them out of the first version.

### 4. Say in which situation the charge is

This is the part that loses money when it is wrong.

| State | When |
| --- | --- |
| `GatewayWaits` | Nobody paid yet |
| `GatewayComing` | The client paid, and the money is not in the balance of the agency. `Day` says when it arrives |
| `GatewayPaid` | The money is in the balance |
| `GatewayBack` | All of it went back to the client |
| `GatewayEnded` | Nobody paid, and nobody can pay anymore |
| `GatewayHeld` | Anything else, such as a contested purchase, **and any situation that you do not know** |

`Gross` is what the client paid, and `Fee` what the service kept. Both are in the smallest unit of the currency: 100.00 is `10000`. Some services send `100.00`, and others count the units of a currency in another way, so test each currency. Never calculate a fee that the service did not say.

### 5. Say what went wrong

Return the error that `call.Do` gave you, because the Core already knows what each one means: the key is wrong, the service is down, or the record does not exist. When the service refuses a request for a reason that a person can solve, return an `sdk.Refusal` with a text of yours. Never put the answer of the service in a text or in an error, because it may have data of the client.

### 6. Write the texts

`Gateway.Texts` of [`sdk/gateway.go`](../sdk/gateway.go) lists them, and the application does not start while one is missing. `_how` has the steps to find the key, one in each line. `_cost_<way>` says what each payment costs: write what the service publishes, and check it again from time to time.

### 7. Check it

```bash
go test ./modules/mybank
make certify MODULE=mybank
```

Your own test reads answers copied from the documentation of the service, one for each situation, as [`examplepay_test.go`](../modules/examplepay/examplepay_test.go) does.

The certification pretends to be a service that answers badly in every way, and refuses a connector that:

- stops the program with an answer that it did not expect;
- sends the key outside of its header;
- sends the same charge or the same refund twice;
- takes an answer that it does not know for a payment;
- hides that the service failed, or confuses a wrong key with a service that is down;
- treats as a mistake the end of something that is already gone;
- believes a warning without a signature, or with an empty secret;
- takes a key that it does not know for a real one.

### 8. Try it with a real test account

**The certification does not know the service.** It cannot tell that an amount is a hundred times too big, or that `paid` there means something else. Only a test account shows that. Turn the module on in **Settings, Modules**, connect the service in **Settings, Online payments** with the test key, and do all of this before any agency uses it:

1. Pay an invoice by each way, and see the amount, the fee, and the day in the finances.
2. Let one expire, and cancel another one.
3. Pay one after it is due, with the fine and the interest.
4. Give back a part of a payment, and then the rest.
5. Contest a card, if the test environment has it.
6. Disconnect the service, and see that it stops warning.

The service warns an address of the internet with `https`, so to see the warnings you need an installation that it can reach. On your computer the Core still finds the payments on its own, but only after some minutes.

## Send it

Open a pull request with the connector, its tests, and what you checked in the test account, without any key. A service changes what it accepts from time to time, so say who takes care of the connector from then on.
