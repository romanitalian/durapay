Feature: Order payment pipeline
  As a customer
  I want to place an order
  So that payment and notifications complete durably

  Scenario: Successful order payment
    Given a pending order for customer "cust-bdd" amount 2500 email "bdd@example.com"
    When the order payment workflow runs
    Then the order status should be "completed"
    And a payment charge should exist
    And an order paid event should be published
    And notifications should be sent on channels "email,sms,push"
