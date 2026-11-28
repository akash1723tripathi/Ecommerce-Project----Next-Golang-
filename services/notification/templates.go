package notification

import (
	"bytes"
	"fmt"
	htmltemplate "html/template"
	"strconv"
	"strings"
	texttemplate "text/template"

	"github.com/akash1723tripathi/go-microservices/events"
)

// Email is a rendered message, ready to send.
type Email struct {
	Subject string
	HTML    string
	Text    string
}

type copyText struct {
	Subject string
	Heading string
	Intro   string
}

var copyFor = map[string]copyText{
	events.TemplateOrderConfirmed: {
		Subject: "Your Stride order is confirmed",
		Heading: "Thanks for your order",
		Intro:   "We've received your payment and we're getting your sneakers ready.",
	},
	events.TemplateOrderShipped: {
		Subject: "Your Stride order is on its way",
		Heading: "Your order has shipped",
		Intro:   "Good news: your sneakers are on their way to you.",
	},
	events.TemplateOrderDelivered: {
		Subject: "Your Stride order was delivered",
		Heading: "Delivered",
		Intro:   "Your order has been delivered. Enjoy every stride.",
	},
	events.TemplateOrderCancelled: {
		Subject: "Your Stride order was cancelled",
		Heading: "Your order was cancelled",
		Intro:   "Your order has been cancelled and your payment will be refunded to your original payment method.",
	},
}

type view struct {
	copyText
	OrderRef  string
	OrderURL  string
	Lines     []lineView
	Subtotal  string
	Shipping  string
	Total     string
	ShipTo    []string
	StoreName string
}

type lineView struct {
	Name, Size, Quantity, Total string
}

func money(cents int64, currency string) string {
	if currency == "" || strings.EqualFold(currency, "USD") {
		return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
	}
	return fmt.Sprintf("%d.%02d %s", cents/100, cents%100, strings.ToUpper(currency))
}

func size(s float64) string {
	return "US " + strconv.FormatFloat(s, 'f', -1, 64)
}

func newView(t events.EmailTask, storefrontURL string) (view, error) {
	c, ok := copyFor[t.Template]
	if !ok {
		return view{}, fmt.Errorf("unknown email template %q", t.Template)
	}
	o := t.Order
	ref := strings.ToUpper(o.ID)
	if len(ref) > 8 {
		ref = ref[len(ref)-8:]
	}
	v := view{
		copyText:  c,
		OrderRef:  ref,
		OrderURL:  strings.TrimRight(storefrontURL, "/") + "/en/default/account/orders",
		Subtotal:  money(o.SubtotalCents, o.Currency),
		Total:     money(o.TotalCents, o.Currency),
		Shipping:  "Free",
		StoreName: "Stride",
	}
	if o.ShippingCents > 0 {
		v.Shipping = money(o.ShippingCents, o.Currency)
	}
	for _, l := range o.Lines {
		v.Lines = append(v.Lines, lineView{
			Name: l.Name, Size: size(l.Size), Quantity: strconv.Itoa(int(l.Quantity)),
			Total: money(l.UnitPriceCents*int64(l.Quantity), o.Currency),
		})
	}
	if a := o.Address; a != nil {
		v.ShipTo = []string{strings.TrimSpace(a.FirstName + " " + a.LastName), a.Street1}
		if a.Street2 != "" {
			v.ShipTo = append(v.ShipTo, a.Street2)
		}
		v.ShipTo = append(v.ShipTo, strings.TrimSpace(a.City+" "+a.CountryArea+" "+a.PostalCode), a.Country)
	}
	return v, nil
}

// html/template escapes every value, so product names and addresses cannot
// inject markup into the email.
var htmlTmpl = htmltemplate.Must(htmltemplate.New("email").Parse(`<!doctype html>
<html><body style="margin:0;background:#f5f5f5;font-family:-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#111">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center" style="padding:32px 16px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background:#fff;border-radius:12px;padding:32px">
<tr><td style="font-size:20px;font-weight:900;font-style:italic;letter-spacing:-0.5px">/ STRIDE</td></tr>
<tr><td style="padding-top:24px;font-size:24px;font-weight:700">{{.Heading}}</td></tr>
<tr><td style="padding-top:8px;font-size:15px;line-height:22px;color:#444">{{.Intro}}</td></tr>
<tr><td style="padding-top:20px;font-size:13px;color:#666">Order #{{.OrderRef}}</td></tr>
<tr><td style="padding-top:12px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="font-size:14px">
{{range .Lines}}<tr><td style="padding:8px 0;border-bottom:1px solid #eee">{{.Name}}<br><span style="color:#666;font-size:12px">{{.Size}} &middot; Qty {{.Quantity}}</span></td><td align="right" style="padding:8px 0;border-bottom:1px solid #eee">{{.Total}}</td></tr>{{end}}
<tr><td style="padding-top:12px;color:#666">Subtotal</td><td align="right" style="padding-top:12px">{{.Subtotal}}</td></tr>
<tr><td style="color:#666">Shipping</td><td align="right">{{.Shipping}}</td></tr>
<tr><td style="padding-top:6px;font-weight:700">Total</td><td align="right" style="padding-top:6px;font-weight:700">{{.Total}}</td></tr>
</table></td></tr>
{{if .ShipTo}}<tr><td style="padding-top:20px;font-size:13px;color:#444;line-height:20px"><strong>Shipping to</strong><br>{{range .ShipTo}}{{.}}<br>{{end}}</td></tr>{{end}}
<tr><td style="padding-top:24px"><a href="{{.OrderURL}}" style="display:inline-block;background:#111;color:#fff;text-decoration:none;padding:12px 20px;border-radius:8px;font-size:14px;font-weight:600">View your orders</a></td></tr>
</table>
<p style="font-size:12px;color:#999;padding-top:16px">You're receiving this because you placed an order at {{.StoreName}}.</p>
</td></tr></table></body></html>`))

var textTmpl = texttemplate.Must(texttemplate.New("email").Parse(`{{.Heading}}

{{.Intro}}

Order #{{.OrderRef}}
{{range .Lines}}
- {{.Name}} ({{.Size}}) x{{.Quantity}}: {{.Total}}{{end}}

Subtotal: {{.Subtotal}}
Shipping: {{.Shipping}}
Total:    {{.Total}}
{{if .ShipTo}}
Shipping to:
{{range .ShipTo}}{{.}}
{{end}}{{end}}
View your orders: {{.OrderURL}}
`))

// Render builds the subject, HTML and plain-text bodies of an email task.
func Render(t events.EmailTask, storefrontURL string) (Email, error) {
	v, err := newView(t, storefrontURL)
	if err != nil {
		return Email{}, err
	}
	var h, txt bytes.Buffer
	if err := htmlTmpl.Execute(&h, v); err != nil {
		return Email{}, err
	}
	if err := textTmpl.Execute(&txt, v); err != nil {
		return Email{}, err
	}
	return Email{Subject: v.Subject, HTML: h.String(), Text: txt.String()}, nil
}
