package gates_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/gateways"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/modules/examplepay"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file is a part of gate 1 for the modules that bring a service that receives money (EM-157). It asks for everything that the Core
// asks, while the service answers badly in every way: what a connector does then is what loses money or charges twice. What a good
// answer means is of each service, and the tests of the module check it.

const gateKey = "key-of-the-gate"

// badService answers everything in the same way, and keeps what was asked.
type badService struct {
	of     *modules.Gateway
	status int // 0 is no answer.
	body   string
	asked  []string
	wrong  string
}

func (s *badService) RoundTrip(r *http.Request) (*http.Response, error) {
	sent := ""
	if r.Body != nil {
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
	}
	s.asked = append(s.asked, r.Method+" "+r.URL.Path+" "+r.URL.RawQuery+" "+sent)
	if strings.Contains(r.URL.String()+sent, gateKey) {
		s.wrong = "puts the key outside of its header, where logs keep it"
	}
	if s.status == 0 {
		return nil, errors.New("no answer")
	}

	return &http.Response{StatusCode: s.status, Header: http.Header{"Location": {"https://elsewhere.test/"}}, Body: io.NopCloser(strings.NewReader(s.body)), Request: r}, nil
}

// repeated is a request that changes something and went twice.
func (s *badService) repeated() bool {
	for i, one := range s.asked {
		if !strings.HasPrefix(one, http.MethodGet+" ") && slices.Contains(s.asked[i+1:], one) {
			return true
		}
	}

	return false
}

// gatewayAct is something that the Core asks a service for. Ends says that it takes something away, which may be gone already.
type gatewayAct struct {
	name string
	ends bool
	run  func(context.Context, sdk.GatewayCall) (*sdk.GatewayCharged, error)
}

func actsOf(one *modules.Gateway) []gatewayAct {
	ref, day := sdk.NewID(), time.Now().AddDate(0, 0, 10).Format(time.DateOnly)
	money := sdk.Money{AmountMinor: 100_00, Currency: one.Currencies[0]}
	payer := sdk.GatewayPayer{Ref: sdk.NewID(), Name: "Ana", Document: "529.982.247-25", Email: "ana@example.com"}
	contacts := []sdk.GatewayContact{{Email: "ana@example.com", Phone: "+55 11 91234-5678"}}
	kept := sdk.GatewayKept{Payer: "payer_1", ID: "kept_1"}
	asked := sdk.GatewayCharge{Ref: ref, Payer: "payer_1", About: "Invoice 1: Site", Amount: money, Due: day, Today: money.AmountMinor, Ways: one.Ways, Fine: 2_00, Interest: 1_00}
	alone := func(err error) (*sdk.GatewayCharged, error) { return nil, err }
	all := []gatewayAct{
		{"Account", false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
			_, err := one.Account(ctx, call)

			return alone(err)
		}},
		{"Listen", false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
			_, err := one.Listen(ctx, call, sdk.GatewayHook{URL: "https://agency.test/webhooks/in/x/1", Email: "ana@example.com", Secret: "word"})

			return alone(err)
		}},
		{"Hears", false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
			hears, err := one.Hears(ctx, call, "hook_1")
			if hears && err != nil {
				err = errors.New("hears, with a mistake")
			}

			return alone(err)
		}},
		{"Deafen", true, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
			return alone(one.Deafen(ctx, call, "hook_1"))
		}},
		{"Payer", false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
			_, err := one.Payer(ctx, call, payer)

			return alone(err)
		}},
		{"Find", false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
			found, err := one.Find(ctx, call, "charge_1")

			return &found, err
		}},
		{"Cancel", true, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
			return alone(one.Cancel(ctx, call, "charge_1"))
		}},
	}
	for _, way := range one.Ways {
		asked := asked
		asked.Ways = []sdk.PayWay{way}
		paid := sdk.GatewayCharged{ID: "charge_1", Ref: ref, State: sdk.GatewayPaid, Way: way, Gross: money.AmountMinor}
		all = append(all,
			gatewayAct{"Charge by " + string(way), false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
				made, err := one.Charge(ctx, call, asked)

				return &made, err
			}},
			gatewayAct{"Show of " + string(way), false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
				shown, err := one.Show(ctx, call, sdk.GatewayCharged{ID: "charge_1", Ref: ref, State: sdk.GatewayWaits}, way)
				if err == nil && shown == (sdk.GatewayShown{}) {
					err = errors.New("shows nothing, without a mistake")
				}

				return alone(err)
			}},
			gatewayAct{"Refund of " + string(way), false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
				_, err := one.Refund(ctx, call, paid, sdk.GatewayRefund{Amount: money, About: "Back", Contacts: contacts})

				return alone(err)
			}},
		)
		if !one.Keeps(way) {
			continue
		}
		yes := asked
		yes.Keeps = &sdk.GatewayYes{UpTo: money.AmountMinor, About: "Site", Who: payer}
		all = append(all,
			gatewayAct{"Charge that keeps " + string(way), false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
				made, err := one.Charge(ctx, call, yes)

				return &made, err
			}},
			gatewayAct{"Again.Charge by " + string(way), false, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
				made, err := one.Again.Charge(ctx, call, asked, kept)

				return &made, err
			}},
			gatewayAct{"Again.Forget of " + string(way), true, func(ctx context.Context, call sdk.GatewayCall) (*sdk.GatewayCharged, error) {
				return alone(one.Again.Forget(ctx, call, kept))
			}},
		)
	}

	return all
}

// checkGateway looks for what would lose money, charge twice, or open the key.
func checkGateway(t *testing.T, found problems, one *modules.Gateway) {
	t.Helper()
	wrong := func(name, format string, args ...any) {
		found.add(contract, "the service %s: %s "+format, append([]any{one.ID, name}, args...)...)
	}
	safely := func(name string, fn func()) {
		defer func() {
			if what := recover(); what != nil {
				wrong(name, "stops the program: %v", what)
			}
		}()
		fn()
	}
	for _, answer := range []struct {
		name   string
		status int
		body   string
		want   error // What the Core has to hear when the service was asked, or nil for any mistake.
	}{
		{"does not answer", 0, "", sdk.ErrGatewayDown},
		{"fails", 500, "{}", sdk.ErrGatewayDown},
		{"is busy", 429, "{}", sdk.ErrGatewayDown},
		{"sends it somewhere else", 302, "", sdk.ErrGatewayDown},
		{"answers a page", 200, "<html></html>", sdk.ErrGatewayDown},
		{"refuses the key", 401, "{}", sdk.ErrGatewayKey},
		{"does not find it", 404, "{}", sdk.ErrNotFound},
		{"refuses", 400, "{}", nil},
		{"answers nothing", 200, "{}", nil},
		{"answers something new", 200, `{"id":"charge_1","object":"payment_intent","status":"SOMETHING_NEW","state":"something_new"}`, nil},
	} {
		for _, act := range actsOf(one) {
			safely(act.name, func() {
				service := &badService{of: one, status: answer.status, body: answer.body}
				client := gateways.New()
				client.Transport = service
				charged, err := act.run(t.Context(), client.With(one, gateKey))
				if service.wrong != "" {
					wrong(act.name, "%s", service.wrong)
				}
				if service.repeated() {
					wrong(act.name, "sends the same request again when the service %s", answer.name)
				}
				if len(service.asked) == 0 {
					return
				}
				switch {
				case answer.status == 200 && answer.want == nil:
					if err == nil && charged != nil && charged.State != "" && charged.State != sdk.GatewayHeld && charged.State != sdk.GatewayWaits {
						wrong(act.name, "takes an answer that it does not know for a charge that is %s", charged.State)
					}
				case answer.status == 404 && (act.ends || act.name == "Hears"):
					if err != nil {
						wrong(act.name, "is a mistake for what is already gone: %v", err)
					}
				case err == nil && !(answer.status == 200 && (act.ends || strings.HasPrefix(act.name, "Refund"))): // Only Find says what became of these.
					wrong(act.name, "says that all is well when the service %s", answer.name)
				case err != nil && answer.want != nil && answer.want != sdk.ErrNotFound && !errors.Is(err, answer.want):
					wrong(act.name, "says %q when the service %s, and not %q", err, answer.name, answer.want)
				}
			})
		}
	}
	for name, test := range map[string]struct {
		headers map[string][]string
		body    string
		secret  string
	}{
		"without a signature": {nil, `{"id":"evt_1"}`, "word"},
		"without a secret":    {map[string][]string{}, `{"id":"evt_1"}`, ""},
		"that is no JSON":     {nil, "<html>", "word"},
		"that is empty":       {nil, "", "word"},
	} {
		safely("Warned", func() {
			if _, err := one.Warned(test.headers, []byte(test.body), test.secret); !errors.Is(err, sdk.ErrGatewayForeign) {
				wrong("Warned", "believes a warning %s: %v", name, err)
			}
		})
	}
	if name, value := one.Sign(gateKey); name == "" || !strings.Contains(value, gateKey) {
		wrong("Sign", "does not put the key in a header")
	}
	if one.IsTest("") == false {
		wrong("IsTest", "takes a key that it does not know for a real one")
	}
}

// wrongService is the example of the guide with a mistake.
type wrongService struct {
	sdk.Module
	one sdk.Gateway
}

func (w wrongService) Gateways() []sdk.Gateway { return []sdk.Gateway{w.one} }

// Each rule about a service has a mistake that proves it.
func TestTheGatesRefuseAServiceThatLosesMoney(t *testing.T) {
	right := examplepay.New()
	good := func() sdk.Gateway { return right.(sdk.GatewayProvider).Gateways()[0] }
	for _, test := range []struct {
		name, says string
		make       func(one *sdk.Gateway)
	}{
		{"nothing", "", func(*sdk.Gateway) {}},
		{"a program that stops", "Find stops the program", func(one *sdk.Gateway) {
			one.Find = func(context.Context, sdk.GatewayCall, string) (sdk.GatewayCharged, error) { panic("no status") }
		}},
		{"the key in the address", "Account puts the key outside of its header", func(one *sdk.Gateway) {
			one.Account = func(ctx context.Context, call sdk.GatewayCall) (sdk.GatewayAccount, error) {
				return sdk.GatewayAccount{}, call.Do(ctx, "GET", "/account?key="+gateKey, nil, &struct{}{})
			}
		}},
		{"a refund that goes twice", "Refund of card sends the same request again when the service does not answer", func(one *sdk.Gateway) {
			refund := one.Refund
			one.Refund = func(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharged, back sdk.GatewayRefund) (string, error) {
				if page, err := refund(ctx, call, c, back); err == nil {
					return page, nil
				}

				return refund(ctx, call, c, back)
			}
		}},
		{"a status that nobody knows is paid", "Find takes an answer that it does not know for a charge that is paid", func(one *sdk.Gateway) {
			find := one.Find
			one.Find = func(ctx context.Context, call sdk.GatewayCall, id string) (sdk.GatewayCharged, error) {
				found, err := find(ctx, call, id)
				found.State = sdk.GatewayPaid

				return found, err
			}
		}},
		{"a charge that is gone", "Cancel is a mistake for what is already gone", func(one *sdk.Gateway) {
			one.Cancel = func(ctx context.Context, call sdk.GatewayCall, id string) error {
				return call.Do(ctx, "DELETE", "/charges/"+id, nil, nil)
			}
		}},
		{"a mistake that nobody hears of", "Charge by card says that all is well when the service fails", func(one *sdk.Gateway) {
			charge := one.Charge
			one.Charge = func(ctx context.Context, call sdk.GatewayCall, c sdk.GatewayCharge) (sdk.GatewayCharged, error) {
				made, _ := charge(ctx, call, c)

				return made, nil
			}
		}},
		{"a wrong key that looks like a problem of the service", "Account says", func(one *sdk.Gateway) {
			account := one.Account
			one.Account = func(ctx context.Context, call sdk.GatewayCall) (sdk.GatewayAccount, error) {
				found, err := account(ctx, call)
				if err != nil {
					err = sdk.ErrGatewayDown
				}

				return found, err
			}
		}},
		{"a warning of anybody", "Warned believes a warning without a signature", func(one *sdk.Gateway) {
			one.Warned = func(map[string][]string, []byte, string) (sdk.GatewayWarning, error) {
				return sdk.GatewayWarning{}, nil
			}
		}},
		{"a key that goes nowhere", "Sign does not put the key in a header", func(one *sdk.Gateway) {
			one.Sign = func(string) (string, string) { return "Authorization", "Bearer" }
		}},
		{"a real charge by mistake", "IsTest takes a key that it does not know for a real one", func(one *sdk.Gateway) {
			one.IsTest = func(string) bool { return false }
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			one := good()
			test.make(&one)
			found := problems{}
			checkGateway(t, found, &modules.Gateway{Module: "examplepay", Gateway: one})
			said := strings.Join(found[contract], "\n")
			if test.says == "" && said != "" || !strings.Contains(said, test.says) {
				t.Errorf("the gate says %q, and not %q", said, test.says)
			}
		})
	}
	for name, mistake := range map[string]func(one *sdk.Gateway){
		"a way that nobody draws":  func(one *sdk.Gateway) { one.Ways = []sdk.PayWay{"cheque"} },
		"the same way twice":       func(one *sdk.Gateway) { one.Ways = []sdk.PayWay{sdk.PayCard, sdk.PayCard} },
		"whole of another way":     func(one *sdk.Gateway) { one.Whole = []sdk.PayWay{sdk.PayPix} },
		"an address without https": func(one *sdk.Gateway) { one.Test = "http://sandbox.examplepay.test" },
	} {
		one := good()
		mistake(&one)
		if _, err := modules.New([]modules.Entry{entryOf(wrongService{right, one})}); err == nil || !strings.Contains(err.Error(), `the service "examplepay"`) {
			t.Errorf("%s: the program starts: %v", name, err)
		}
	}
}
