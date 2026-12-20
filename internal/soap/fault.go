package soap

import (
	"encoding/xml"
	"slices"
	"strings"
)

// ErrorNamespace is the ONVIF error namespace, conventionally bound to the
// "ter" prefix, that ONVIF fault subcodes such as ter:NotAuthorized live in.
const ErrorNamespace = "http://www.onvif.org/ver10/error"

// Fault represents a SOAP 1.2 fault as it appears on the wire.
type Fault struct {
	XMLName xml.Name `xml:"http://www.w3.org/2003/05/soap-envelope Fault"`
	// TerNamespace, when set, binds the "ter" prefix on the Fault element so
	// a "ter:" subcode written by a server resolves. Set it to ErrorNamespace.
	// It is ignored when decoding.
	TerNamespace string   `xml:"xmlns:ter,attr,omitempty"`
	Code         string   `xml:"Code>Value"`
	Subcode      *Subcode `xml:"Code>Subcode,omitempty"`
	Reason       string   `xml:"Reason>Text"`
	Detail       string   `xml:"Detail,omitempty"`
}

// Subcode is a SOAP 1.2 fault subcode. Subcodes nest: ONVIF reports a missing
// profile as Sender, then ter:InvalidArgVal, then ter:NoProfile.
type Subcode struct {
	Value   string   `xml:"Value"`
	Subcode *Subcode `xml:"Subcode,omitempty"`
}

// FaultError is the error a call returns when the device answers with a SOAP
// fault. It matches ErrSOAPFault with errors.Is, and ErrAuthenticationFailed
// too when a subcode says the device refused the credentials.
type FaultError struct {
	// Code is the fault code as sent, such as "SOAP-ENV:Sender".
	Code string
	// Subcodes is the subcode chain as sent, outermost first, such as
	// ["ter:InvalidArgVal", "ter:NoProfile"]. It is nil when there is none.
	Subcodes []string
	// Reason is the human-readable reason. Its wording varies by vendor,
	// firmware and language, so classify faults by Subcodes instead.
	Reason string
	// Detail is the text of the Detail element, if any.
	Detail string
}

// authSubcodes are the local names of the subcodes that mean the device
// refused the credentials: ONVIF's ter:NotAuthorized (ONVIF Core, which also
// uses it when the user's level is too low for the operation) and
// WS-Security's wsse:FailedAuthentication.
var authSubcodes = []string{"NotAuthorized", "FailedAuthentication"}

func newFaultError(fault *Fault) *FaultError {
	e := &FaultError{
		Code:   strings.TrimSpace(fault.Code),
		Reason: strings.TrimSpace(fault.Reason),
		Detail: strings.TrimSpace(fault.Detail),
	}

	for sub := fault.Subcode; sub != nil; sub = sub.Subcode {
		e.Subcodes = append(e.Subcodes, strings.TrimSpace(sub.Value))
	}

	return e
}

// Error formats the fault as "SOAP fault: [Code/Subcode...] Reason: Detail".
func (e *FaultError) Error() string {
	var b strings.Builder

	b.WriteString(ErrSOAPFault.Error())
	b.WriteString(": [")
	b.WriteString(e.Code)

	for _, sub := range e.Subcodes {
		b.WriteByte('/')
		b.WriteString(sub)
	}

	b.WriteString("] ")
	b.WriteString(e.Reason)

	if e.Detail != "" {
		b.WriteString(": ")
		b.WriteString(e.Detail)
	}

	return b.String()
}

// Unwrap lets errors.Is match ErrSOAPFault, and ErrAuthenticationFailed when
// a subcode means the device refused the credentials.
func (e *FaultError) Unwrap() []error {
	if slices.ContainsFunc(authSubcodes, e.HasSubcode) {
		return []error{ErrSOAPFault, ErrAuthenticationFailed}
	}

	return []error{ErrSOAPFault}
}

// HasSubcode reports whether any subcode has the same local name as name.
// Prefixes are compared away because each document binds its own: one
// camera's "ter:NotAuthorized" is another's "onvif:NotAuthorized", so
// HasSubcode("ter:NotAuthorized") and HasSubcode("NotAuthorized") match both.
func (e *FaultError) HasSubcode(name string) bool {
	want := localName(name)
	if want == "" {
		return false
	}

	for _, sub := range e.Subcodes {
		if localName(sub) == want {
			return true
		}
	}

	return false
}

// localName strips the prefix from a QName such as "ter:NotAuthorized".
func localName(qname string) string {
	qname = strings.TrimSpace(qname)
	if i := strings.LastIndexByte(qname, ':'); i >= 0 {
		return qname[i+1:]
	}

	return qname
}
