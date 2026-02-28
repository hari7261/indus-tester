package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"time"
)

// Simple mock HTTP server for testing INDUS Tester
func main() {
	rand.Seed(time.Now().UnixNano())

	http.HandleFunc("/", handleHome)
	http.HandleFunc("/healthz", handleHealth)
	http.HandleFunc("/api/users", handleUsers)
	http.HandleFunc("/api/products", handleProducts)
	http.HandleFunc("/api/products/", handleProductDetail)
	http.HandleFunc("/api/orders", handleOrders)
	http.HandleFunc("/api/cart", handleCart)
	http.HandleFunc("/api/checkout", handleCheckout)
	http.HandleFunc("/api/reports/summary", handleReports)

	addr := ":8080"
	log.Printf("🚀 Mock server starting on %s", addr)
	log.Printf("   Test with: curl http://localhost:8080/healthz")
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}

func handleHome(w http.ResponseWriter, r *http.Request) {
	simulateLatency(10, 50)
	w.Header().Set("Content-Type", "text/html")
	fmt.Fprintf(w, "<html><body><h1>Mock API Server</h1></body></html>")
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	simulateLatency(1, 5)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func handleUsers(w http.ResponseWriter, r *http.Request) {
	simulateLatency(50, 200)
	maybeError(w, 0.01) // 1% error rate
	
	users := []map[string]interface{}{
		{"id": 1, "name": "Alice", "email": "alice@example.com"},
		{"id": 2, "name": "Bob", "email": "bob@example.com"},
		{"id": 3, "name": "Charlie", "email": "charlie@example.com"},
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(users)
}

func handleProducts(w http.ResponseWriter, r *http.Request) {
	simulateLatency(100, 300)
	maybeError(w, 0.02) // 2% error rate
	
	products := []map[string]interface{}{
		{"id": 1, "name": "Widget", "price": 19.99},
		{"id": 2, "name": "Gadget", "price": 29.99},
		{"id": 3, "name": "Doohickey", "price": 39.99},
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(products)
}

func handleProductDetail(w http.ResponseWriter, r *http.Request) {
	simulateLatency(80, 250)
	maybeError(w, 0.01)
	
	product := map[string]interface{}{
		"id":          42,
		"name":        "Super Widget",
		"price":       49.99,
		"description": "The best widget money can buy",
		"stock":       100,
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(product)
}

func handleOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		simulateLatency(200, 500)
		maybeError(w, 0.03) // 3% error rate for writes
		
		order := map[string]interface{}{
			"id":     rand.Intn(10000),
			"status": "created",
			"total":  99.99,
		}
		
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(order)
	} else {
		simulateLatency(100, 200)
		maybeError(w, 0.01)
		
		order := map[string]interface{}{
			"id":     1,
			"status": "shipped",
			"total":  99.99,
		}
		
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(order)
	}
}

func handleCart(w http.ResponseWriter, r *http.Request) {
	simulateLatency(150, 400)
	maybeError(w, 0.02)
	
	cart := map[string]interface{}{
		"items": []map[string]interface{}{
			{"product_id": 42, "quantity": 1, "price": 49.99},
		},
		"total": 49.99,
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(cart)
}

func handleCheckout(w http.ResponseWriter, r *http.Request) {
	simulateLatency(300, 800)
	maybeError(w, 0.05) // 5% error rate for checkout
	
	result := map[string]interface{}{
		"order_id":       rand.Intn(10000),
		"status":         "confirmed",
		"payment_status": "paid",
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func handleReports(w http.ResponseWriter, r *http.Request) {
	// Simulate heavy query
	simulateLatency(500, 2000)
	maybeError(w, 0.02)
	
	report := map[string]interface{}{
		"total_orders":  12345,
		"total_revenue": 999999.99,
		"avg_order":     80.99,
	}
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(report)
}

func simulateLatency(minMs, maxMs int) {
	latency := time.Duration(minMs+rand.Intn(maxMs-minMs)) * time.Millisecond
	time.Sleep(latency)
}

func maybeError(w http.ResponseWriter, errorRate float64) {
	if rand.Float64() < errorRate {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "internal server error"})
		panic("error injected")
	}
}
